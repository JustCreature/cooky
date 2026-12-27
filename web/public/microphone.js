// Runs beside the page, so that a slow screen loses no sound. It hands over what the microphone hears in pieces of about 40 ms.
class Microphone extends AudioWorkletProcessor {
  heard = new Float32Array(2048);
  length = 0;

  process([input]) {
    for (const sample of input?.[0] ?? []) {
      this.heard[this.length++] = sample;
      if (this.length === this.heard.length) {
        this.port.postMessage(this.heard);
        this.length = 0;
      }
    }
    return true;
  }
}

registerProcessor("microphone", Microphone);
