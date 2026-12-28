// The Windows Bluetooth radio, as a program: lines in, lines out. It finds other copies of Strata, connects to them and
// carries bytes in order; what they mean is decided in native/net/transport/mesh.go. It is told "on", "off",
// "send LINK HEX" and "close LINK", and says "up LINK MTU", "data LINK HEX", "down LINK" and "state WORD".
//   cl /std:c++20 /EHsc /O2 /MT desktop\ble\windows.cpp /Fe:strata-ble.exe windowsapp.lib
//
// It does both halves, like every device: others can find it and connect to it (even link numbers), and it looks for
// others and connects to them (odd). The found half cannot hang up here, so it says goodbye with a single byte.
#include <winrt/Windows.Devices.Bluetooth.h>
#include <winrt/Windows.Devices.Bluetooth.Advertisement.h>
#include <winrt/Windows.Devices.Bluetooth.GenericAttributeProfile.h>
#include <winrt/Windows.Devices.Radios.h>
#include <winrt/Windows.Foundation.h>
#include <winrt/Windows.Foundation.Collections.h>
#include <winrt/Windows.Storage.Streams.h>
#include <algorithm>
#include <chrono>
#include <condition_variable>
#include <deque>
#include <iostream>
#include <map>
#include <memory>
#include <mutex>
#include <sstream>
#include <string>
#include <thread>
#include <vector>

using namespace winrt;
using namespace winrt::Windows::Devices::Bluetooth;
using namespace winrt::Windows::Devices::Bluetooth::Advertisement;
using namespace winrt::Windows::Devices::Bluetooth::GenericAttributeProfile;
using namespace winrt::Windows::Storage::Streams;
namespace radios = winrt::Windows::Devices::Radios;
using Bytes = std::vector<uint8_t>;
using Clock = std::chrono::steady_clock;

// The same in src/app/strata/android/Radio.java and ios/Strata/BLE.swift.
static const guid SERVICE{0x5b1e7a30, 0x6c0f, 0x4e0b, {0x9d, 0x55, 0x57, 0xa7, 0xa3, 0xe1, 0xc0, 0xde}};
static const guid PIPE{0x5b1e7a31, 0x6c0f, 0x4e0b, {0x9d, 0x55, 0x57, 0xa7, 0xa3, 0xe1, 0xc0, 0xde}};
static const size_t MAX_OUT = 3, MAX_IN = 4, MAX_QUEUE = 512;
static const auto RETRY = std::chrono::seconds(30), DUPLICATE = std::chrono::seconds(300), NOW = std::chrono::seconds(0);

static std::mutex sayLock;
static void say(const std::string& s) { std::lock_guard g(sayLock); std::cout << s << "\n" << std::flush; }

static std::string hex(const Bytes& b) {
    static const char* d = "0123456789abcdef";
    std::string s;
    s.reserve(b.size() * 2);
    for (uint8_t x : b) { s += d[x >> 4]; s += d[x & 15]; }
    return s;
}
static Bytes unhex(const std::string& s) {
    auto v = [](char c) { return uint8_t(c <= '9' ? c - '0' : (c | 32) - 'a' + 10); };
    Bytes b;
    for (size_t i = 0; i + 1 < s.size(); i += 2) b.push_back(uint8_t(v(s[i]) << 4 | v(s[i + 1])));
    return b;
}
static IBuffer buffer(const Bytes& b) { DataWriter w; w.WriteBytes(b); return w.DetachBuffer(); }
static Bytes bytes(const IBuffer& b) { Bytes v(b ? b.Length() : 0); if (!v.empty()) DataReader::FromBuffer(b).ReadBytes(v); return v; }

struct Link {
    int id = 0;
    bool up = false, dead = false;
    uint64_t address = 0;            // when we connected to them
    std::wstring who;                // when they connected to us
    BluetoothLEDevice device{nullptr};
    GattDeviceService service{nullptr};
    GattSession session{nullptr};
    GattCharacteristic pipe{nullptr};
    GattSubscribedClient client{nullptr};
    std::deque<Bytes> queue;
    std::condition_variable wake;
};
using LinkPtr = std::shared_ptr<Link>;

static std::mutex mu;                // guards everything below, and the links
static bool wanted = false, running = false, connecting = false;
static int nextId = 0;
static std::map<uint64_t, LinkPtr> out;
static std::map<std::wstring, LinkPtr> into;
static std::map<uint64_t, Clock::time_point> rest;
static std::string told;
static BluetoothLEAdvertisementWatcher watcher{nullptr};
static GattServiceProvider provider{nullptr};
static GattLocalCharacteristic own{nullptr};
static radios::Radio radio{nullptr};

static void state(const std::string& s) { if (wanted && told != s) { told = s; say("state " + s); } }  // with mu

static void goodbye(const GattSubscribedClient& c, const GattLocalCharacteristic& from) {
    if (c && from) try { from.NotifyValueAsync(buffer({0}), c); } catch (...) { }
}

/** Ends a link, or an attempt at one, and leaves that address alone for a while. With mu. */
static void drop(const LinkPtr& l, Clock::duration pause, bool gone = false) {
    if (l->dead) return;
    l->dead = true;
    l->wake.notify_all();
    if (l->address) out.erase(l->address); else into.erase(l->who);
    if (!gone && l->client) goodbye(l->client, own);
    // A second link to the same device was refused because this one existed. It may be needed now.
    if (l->up && pause != DUPLICATE) rest.clear();
    if (l->address && pause != NOW) rest[l->address] = Clock::now() + pause;
    if (l->up) say("down " + std::to_string(l->id));
    if (l->address) std::thread([l] {  // closing can wait for Windows, and its events want our lock
        init_apartment();
        try { if (l->session) l->session.Close(); } catch (...) { }
        try { if (l->service) l->service.Close(); } catch (...) { }
        try { if (l->device) l->device.Close(); } catch (...) { }
    }).detach();
}

/** Sends what is waiting for one link, a piece at a time. */
static void sender(LinkPtr l) {
    init_apartment();
    std::unique_lock g(mu);
    while (!l->dead) {
        if (l->queue.empty()) { l->wake.wait(g); continue; }
        Bytes b = std::move(l->queue.front());
        l->queue.pop_front();
        auto from = own;
        g.unlock();
        bool ok = false;
        try {
            if (l->address) ok = l->pipe.WriteValueAsync(buffer(b), GattWriteOption::WriteWithoutResponse).get() == GattCommunicationStatus::Success;
            else if (from) ok = from.NotifyValueAsync(buffer(b), l->client).get().Status() == GattCommunicationStatus::Success;
        } catch (...) { }
        g.lock();
        if (!ok) drop(l, RETRY);
    }
}

static void up(const LinkPtr& l, int mtu) {  // with mu
    l->up = true;
    nextId += 2;
    l->id = l->address ? nextId - 1 : nextId;
    say("up " + std::to_string(l->id) + " " + std::to_string(std::clamp(mtu, 20, 509)));
    std::thread(sender, l).detach();
}

// ---- links we make ----

static void reach(LinkPtr l, BluetoothAddressType kind) {
    init_apartment();
    bool ok = false;
    try {
        l->device = BluetoothLEDevice::FromBluetoothAddressAsync(l->address, kind).get();
        if (l->device) {
            l->session = GattSession::FromDeviceIdAsync(l->device.BluetoothDeviceId()).get();
            if (l->session && l->session.CanMaintainConnection()) l->session.MaintainConnection(true);
            auto services = l->device.GetGattServicesForUuidAsync(SERVICE, BluetoothCacheMode::Uncached).get();
            if (services.Status() == GattCommunicationStatus::Success && services.Services().Size() > 0) {
                l->service = services.Services().GetAt(0);
                auto found = l->service.GetCharacteristicsForUuidAsync(PIPE, BluetoothCacheMode::Uncached).get();
                if (found.Status() == GattCommunicationStatus::Success && found.Characteristics().Size() > 0) {
                    l->pipe = found.Characteristics().GetAt(0);
                    std::weak_ptr<Link> w = l;
                    l->pipe.ValueChanged([w](auto&&, const GattValueChangedEventArgs& a) {
                        auto l = w.lock();
                        if (!l) return;
                        std::lock_guard g(mu);
                        Bytes b = bytes(a.CharacteristicValue());
                        if (b.size() == 1) drop(l, DUPLICATE);
                        else if (l->up && !l->dead && !b.empty()) say("data " + std::to_string(l->id) + " " + hex(b));
                    });
                    l->device.ConnectionStatusChanged([w](const BluetoothLEDevice& d, auto&&) {
                        auto l = w.lock();
                        if (!l || d.ConnectionStatus() == BluetoothConnectionStatus::Connected) return;
                        std::lock_guard g(mu);
                        if (l->up) drop(l, RETRY);
                    });
                    ok = l->pipe.WriteClientCharacteristicConfigurationDescriptorAsync(GattClientCharacteristicConfigurationDescriptorValue::Notify).get() == GattCommunicationStatus::Success;
                }
            }
        }
    } catch (...) { ok = false; }
    int mtu = 20;
    try { if (l->session) mtu = l->session.MaxPduSize() - 3; } catch (...) { }
    std::lock_guard g(mu);
    connecting = false;
    if (l->dead) return;  // switched off meanwhile
    if (ok) up(l, mtu); else drop(l, RETRY);
}

static void seen(const BluetoothLEAdvertisementReceivedEventArgs& a) {
    std::lock_guard g(mu);
    uint64_t at = a.BluetoothAddress();
    auto now = Clock::now();
    std::erase_if(rest, [now](auto& r) { return r.second < now; });
    if (!running || connecting || out.count(at) || rest.count(at) || out.size() >= MAX_OUT) return;
    auto l = std::make_shared<Link>();
    l->address = at;
    out[at] = l;
    connecting = true;
    std::thread(reach, l, a.BluetoothAddressType()).detach();
}

// ---- links others make ----

static void subscribers(const GattLocalCharacteristic& c) {
    std::lock_guard g(mu);
    if (!running || c != own) return;
    std::map<std::wstring, GattSubscribedClient> now;
    for (auto&& s : c.SubscribedClients()) now.insert_or_assign(std::wstring(s.Session().DeviceId().Id()), s);
    std::vector<LinkPtr> gone;
    for (auto& [who, l] : into) if (!now.count(who)) gone.push_back(l);
    for (auto& l : gone) drop(l, NOW, true);
    for (auto& [who, s] : now) {
        if (into.count(who)) continue;
        if (into.size() >= MAX_IN) { goodbye(s, own); continue; }
        auto l = std::make_shared<Link>();
        l->who = who;
        l->client = s;
        into[who] = l;
        up(l, s.MaxNotificationSize());
    }
}

static std::mutex writes;  // one at a time, to keep their order
static void written(const GattLocalCharacteristic& c, const GattWriteRequestedEventArgs& a) {
    auto later = a.GetDeferral();
    try {
        std::lock_guard order(writes);
        auto r = a.GetRequestAsync().get();
        if (r) {
            Bytes b = bytes(r.Value());
            if (r.Option() == GattWriteOption::WriteWithResponse) r.Respond();
            std::lock_guard g(mu);
            auto l = into.find(std::wstring(a.Session().DeviceId().Id()));
            if (l != into.end() && !b.empty()) say("data " + std::to_string(l->second->id) + " " + hex(b));
            else if (l == into.end()) for (auto&& s : c.SubscribedClients()) if (s.Session().DeviceId().Id() == a.Session().DeviceId().Id()) goodbye(s, own);
        }
    } catch (...) { }
    later.Complete();
}

// ---- on and off ----

static void halt() {
    BluetoothLEAdvertisementWatcher w{nullptr};
    GattServiceProvider p{nullptr};
    {
        std::lock_guard g(mu);
        running = false;
        std::vector<LinkPtr> all;
        for (auto& [k, l] : out) all.push_back(l);
        for (auto& [k, l] : into) all.push_back(l);
        for (auto& l : all) drop(l, NOW);
        rest.clear();
        std::swap(w, watcher);
        std::swap(p, provider);
        own = nullptr;
    }
    try { if (w) w.Stop(); } catch (...) { }
    try { if (p) p.StopAdvertising(); } catch (...) { }
}

/** Main thread. Also called every few seconds, because Bluetooth can be switched on at any time. */
static void start() {
    { std::lock_guard g(mu); if (!wanted) return; }
    std::string s = "on";
    bool peripheral = true;
    try {
        auto adapter = BluetoothAdapter::GetDefaultAsync().get();
        if (!adapter || !adapter.IsLowEnergySupported()) s = "none";
        else {
            peripheral = adapter.IsPeripheralRoleSupported();
            radio = adapter.GetRadioAsync().get();
            if (radio && radio.State() != radios::RadioState::On) s = "off";
        }
    } catch (const hresult_access_denied&) { s = "denied"; } catch (...) { s = "none"; }
    bool was;
    { std::lock_guard g(mu); was = running; }
    if (s != "on") { if (was) halt(); std::lock_guard g(mu); state(s); return; }
    if (was) return;
    try {
        BluetoothLEAdvertisementWatcher w;
        w.AdvertisementFilter().Advertisement().ServiceUuids().Append(SERVICE);
        w.ScanningMode(BluetoothLEScanningMode::Passive);
        w.Received([](auto&&, const BluetoothLEAdvertisementReceivedEventArgs& a) { try { seen(a); } catch (...) { } });
        GattServiceProvider p{nullptr};
        GattLocalCharacteristic c{nullptr};
        if (peripheral) {  // some computers can only look
            auto made = GattServiceProvider::CreateAsync(SERVICE).get();
            if (made.Error() == BluetoothError::Success) {
                p = made.ServiceProvider();
                GattLocalCharacteristicParameters q;
                q.CharacteristicProperties(GattCharacteristicProperties::Write | GattCharacteristicProperties::WriteWithoutResponse | GattCharacteristicProperties::Notify);
                q.WriteProtectionLevel(GattProtectionLevel::Plain);
                q.ReadProtectionLevel(GattProtectionLevel::Plain);
                auto r = p.Service().CreateCharacteristicAsync(PIPE, q).get();
                if (r.Error() == BluetoothError::Success) {
                    c = r.Characteristic();
                    c.SubscribedClientsChanged([](const GattLocalCharacteristic& x, auto&&) { try { subscribers(x); } catch (...) { } });
                    c.WriteRequested([](const GattLocalCharacteristic& x, const GattWriteRequestedEventArgs& a) { written(x, a); });
                } else p = nullptr;
            }
        }
        { std::lock_guard g(mu); watcher = w; provider = p; own = c; running = true; }
        if (p) {
            GattServiceProviderAdvertisingParameters q;
            q.IsConnectable(true);
            q.IsDiscoverable(true);
            p.StartAdvertising(q);
        }
        w.Start();
        std::lock_guard g(mu);
        state("on");
    } catch (const hresult_error& e) {
        halt();
        std::lock_guard g(mu);
        state(e.code() == hresult(static_cast<int32_t>(0x80070005)) ? "denied" : "off");
    }
}

int main() {
    init_apartment();
    std::mutex m;
    std::condition_variable news;
    std::deque<std::string> lines;
    bool over = false;
    std::thread([&] {
        for (std::string l; std::getline(std::cin, l);) { std::lock_guard g(m); lines.push_back(l); news.notify_one(); }
        std::lock_guard g(m);
        over = true;
        news.notify_one();
    }).detach();
    for (;;) {
        std::string line;
        {
            std::unique_lock g(m);
            news.wait_for(g, std::chrono::seconds(10), [&] { return over || !lines.empty(); });
            if (!lines.empty()) { line = lines.front(); lines.pop_front(); }
            else if (over) break;  // Strata has quit
        }
        if (line.empty()) { start(); continue; }
        std::istringstream f(line);
        std::string what, data;
        int id = 0;
        f >> what >> id >> data;
        if (what == "on" || what == "off") {
            halt();
            { std::lock_guard g(mu); wanted = what == "on"; told.clear(); }
            start();
            continue;
        }
        std::lock_guard g(mu);
        LinkPtr l;
        if (id % 2) { for (auto& [k, x] : out) if (x->up && x->id == id) l = x; }
        else for (auto& [k, x] : into) if (x->up && x->id == id) l = x;
        if (!l) continue;
        if (what == "close") drop(l, DUPLICATE);
        else if (what == "send") {
            if (l->queue.size() >= MAX_QUEUE) { drop(l, RETRY); continue; }  // it has stopped listening
            l->queue.push_back(unhex(data));
            l->wake.notify_one();
        }
    }
    halt();
    std::cout.flush();
    _exit(0);
}
