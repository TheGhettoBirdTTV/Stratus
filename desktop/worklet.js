'use strict';
registerProcessor('strata', class extends AudioWorkletProcessor {
  constructor() {
    super();
    this.mic = new Int16Array(320); this.at = 0;
    this.queue = []; this.pos = 0; this.waiting = true;
    this.port.onmessage = (e) => {
      this.queue.push(new Int16Array(e.data));
      while (this.queue.length > 12) { this.queue.shift(); this.pos = 0; }  // never let delay build up
    };
  }
  process(inputs, outputs) {
    const i = inputs[0][0], o = outputs[0][0];
    if (i) for (let k = 0; k < i.length; k++) {
      this.mic[this.at++] = Math.max(-32768, Math.min(32767, i[k] * 32768));
      if (this.at === 320) { const b = this.mic.slice().buffer; this.port.postMessage(b, [b]); this.at = 0; }
    }
    if (this.waiting && this.queue.length >= 3) this.waiting = false;
    if (!this.waiting) for (let k = 0; k < o.length; k++) {
      if (!this.queue.length) { this.waiting = true; break; }
      o[k] = this.queue[0][this.pos++] / 32768;
      if (this.pos === this.queue[0].length) { this.queue.shift(); this.pos = 0; }
    }
    return true;
  }
});
