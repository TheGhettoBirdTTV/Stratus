"use strict";
/** Recording, playing, shrinking pictures, and moving bytes into the app. No screens here. */
var Media = (function () {
  var PIECE = 32768, BATCH = 6 * PIECE, LONGEST = 5 * 60 * 1000;

  // ---- moving bytes into the app, a slice at a time ----
  function base64(buffer) {
    var b = new Uint8Array(buffer), s = "";
    for (var i = 0; i < b.length; i += 8192) s += String.fromCharCode.apply(null, b.subarray(i, i + 8192));
    return btoa(s);
  }
  function unbase64(text) {
    var s = atob(text), b = new Uint8Array(s.length);
    for (var i = 0; i < s.length; i++) b[i] = s.charCodeAt(i);
    return b.buffer;
  }
  function store(api, blob, progress, done) {
    var name;
    try { name = api("begin").blob; } catch (e) { done(e); return; }
    (function next(at) {
      if (at >= blob.size) { done(null, name); return; }
      if (!progress(at / blob.size)) { api("discard", name); done(new Error("Cancelled")); return; }
      var r = new FileReader();
      r.onload = function () {
        try { api("bytes", name, base64(r.result)); } catch (e) { api("discard", name); done(e); return; }
        setTimeout(function () { next(at + BATCH); }, 0);
      };
      r.onerror = function () { api("discard", name); done(new Error("That file could not be read.")); };
      r.readAsArrayBuffer(blob.slice(at, at + BATCH));
    })(0);
  }

  // ---- pictures: redrawn, so nothing hidden in the original file (place, time, camera) goes along ----
  function photo(file, done) {
    var url = URL.createObjectURL(file), img = new Image();
    img.onerror = function () { URL.revokeObjectURL(url); done(new Error("unreadable")); };
    img.onload = function () {
      URL.revokeObjectURL(url);
      var w = img.naturalWidth, t = img.naturalHeight, k = Math.min(1, 2048 / Math.max(w, t));
      if (!w || !t) { done(new Error("unreadable")); return; }
      function draw(k) {
        var c = document.createElement("canvas"), x = c.getContext("2d");
        c.width = Math.max(1, Math.round(w * k)); c.height = Math.max(1, Math.round(t * k));
        x.fillStyle = "#fff"; x.fillRect(0, 0, c.width, c.height);
        x.drawImage(img, 0, 0, c.width, c.height);
        return c;
      }
      var full = draw(k), small = draw(28 / Math.max(w, t)).toDataURL("image/jpeg", .6);
      full.toBlob(function (b) {
        if (!b) { done(new Error("unreadable")); return; }
        done(null, { blob: b, kind: "image", mime: "image/jpeg", w: full.width, h: full.height, thumb: small.slice(small.indexOf(",") + 1) });
      }, "image/jpeg", .84);
    };
    img.src = url;
  }

  /** A square cut from the middle, small enough to travel with a hello. */
  function face(file, done) {
    photo(file, function (err, p) {
      if (err) { done(err); return; }
      var url = URL.createObjectURL(p.blob), img = new Image();
      img.onload = function () {
        URL.revokeObjectURL(url);
        var side = Math.min(img.naturalWidth, img.naturalHeight), c = document.createElement("canvas"), out, q = .85;
        c.width = c.height = 320;
        c.getContext("2d").drawImage(img, (img.naturalWidth - side) / 2, (img.naturalHeight - side) / 2, side, side, 0, 0, 320, 320);
        do { out = c.toDataURL("image/jpeg", q); q -= .1; } while (out.length > 42000 && q > .1);
        done(null, out);
      };
      img.src = url;
    });
  }

  // ---- playing one voice message at a time ----
  var ctx = null, now = null, painters = {};
  function context() { if (!ctx) ctx = new (window.AudioContext || window.webkitAudioContext)(); if (ctx.state === "suspended") ctx.resume(); return ctx; }
  function view() { return now && now.sound ? { at: Math.min(now.sound.duration, now.playing ? now.from + ctx.currentTime - now.began : now.from), length: now.sound.duration, playing: now.playing } : null; }
  function paint() { if (now && painters[now.name]) painters[now.name](view()); }
  function quiet() { if (now && now.source) { now.source.onended = null; try { now.source.stop(); } catch (e) { } now.source = null; } }
  function pause() { if (!now || !now.playing) return; now.from = view().at; now.playing = false; quiet(); paint(); }
  function stop() { if (!now) return; var n = now; quiet(); now = null; if (painters[n.name]) painters[n.name](null); }
  function resume() {
    quiet();
    var s = now.source = ctx.createBufferSource();
    s.buffer = now.sound;
    s.connect(ctx.destination);
    s.onended = stop;
    s.start(0, now.from);
    now.began = ctx.currentTime;
    now.playing = true;
    (function tick() { if (now && now.source === s) { paint(); requestAnimationFrame(tick); } })();
  }
  /** share: where to start, 0-1; left out, this toggles between playing and paused. */
  function play(name, fetch, share, painter, failed) {
    painters[name] = painter;
    if (now && now.name === name) {
      if (!now.sound) return;
      if (share == null && now.playing) { pause(); return; }
      if (share != null) now.from = share * now.sound.duration;
      context(); resume();
      return;
    }
    stop();
    context();
    var mine = now = { name: name, from: 0, playing: false };
    ctx.decodeAudioData(unbase64(fetch()), function (sound) {
      if (now !== mine) return;
      now.sound = sound;
      now.from = (share || 0) * sound.duration;
      resume();
    }, function () { if (now === mine) now = null; failed(); });
  }
  /** A short sound of ours. A new one takes the place of the last. */
  function chime(data) {
    stop();
    context();
    var mine = now = { name: "chime", from: 0, playing: false };
    ctx.decodeAudioData(unbase64(data), function (sound) { if (now === mine) { now.sound = sound; resume(); } }, function () { if (now === mine) now = null; });
  }
  function watch(name, painter) { painters[name] = painter; return now && now.name === name ? view() : null; }

  // ---- recording ----
  function recorder() {
    var stream = null, rec = null, parts = [], levels = [], timer = null, began = 0, ms = 0, waiting = null, show = null, over = false, meter = null, source = null;
    function release() { clearInterval(timer); timer = null; if (source) { source.disconnect(); source = null; } if (stream) stream.getTracks().forEach(function (t) { t.stop(); }); stream = null; }
    function halt() { if (rec && rec.state === "recording") { ms = Date.now() - began; rec.stop(); } release(); if (show) show(levels, ms, false); }
    function result() {
      var out = "", n = 40;
      for (var i = 0; i < n; i++) {
        var a = Math.floor(i * levels.length / n), b = Math.max(a + 1, Math.floor((i + 1) * levels.length / n)), top = 0;
        for (var k = a; k < b; k++) top = Math.max(top, levels[k] || 0);
        out += ("0" + Math.round(top * 2.55).toString(16)).slice(-2);
      }
      return { blob: new Blob(parts, { type: rec && rec.mimeType ? rec.mimeType.split(";")[0] : "audio/webm" }), ms: ms, wave: out };
    }
    return {
      start: function (painter, done) {
        show = painter;
        navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: false, noiseSuppression: true, autoGainControl: true, channelCount: 1 } }).then(function (s) {
          if (over) { s.getTracks().forEach(function (t) { t.stop(); }); return; }
          stream = s;
          var type = ["audio/webm;codecs=opus", "audio/webm"].filter(function (t) { return MediaRecorder.isTypeSupported(t); })[0];
          rec = new MediaRecorder(s, type ? { mimeType: type, audioBitsPerSecond: 24000 } : { audioBitsPerSecond: 32000 });
          rec.ondataavailable = function (e) { if (e.data.size) parts.push(e.data); };
          rec.onstop = function () { var w = waiting; waiting = null; if (w) w(result()); };
          source = context().createMediaStreamSource(s);
          meter = ctx.createAnalyser();
          meter.fftSize = 1024;
          source.connect(meter);
          var wave = new Uint8Array(1024);
          rec.start(1000);
          began = Date.now();
          timer = setInterval(function () {
            meter.getByteTimeDomainData(wave);
            var sum = 0;
            for (var i = 0; i < wave.length; i++) sum += (wave[i] - 128) * (wave[i] - 128);
            levels.push(Math.max(0, Math.min(100, (20 * Math.log10(Math.sqrt(sum / wave.length) / 128 + 1e-5) + 50) * 2.4)));
            ms = Date.now() - began;
            show(levels, ms, true);
            if (ms >= LONGEST) halt();
          }, 100);
          done(null);
        }).catch(function (e) { release(); done(e); });
      },
      pause: halt,
      finish: function (done) {
        if (!rec) { done(null); return; }
        if (rec.state === "recording") { waiting = done; halt(); } else setTimeout(function () { done(result()); }, 60);
      },
      cancel: function () { over = true; waiting = null; halt(); parts = []; }
    };
  }

  return { store: store, photo: photo, face: face, play: play, stop: stop, watch: watch, chime: chime, recorder: recorder };
})();
