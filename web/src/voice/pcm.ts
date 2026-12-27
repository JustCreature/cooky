// Gemini wants and sends sound as 16 bit numbers. Browsers use numbers from -1 to 1, and microphones their own sample rate.

export const toNumber = (sample: number) => Math.round(Math.max(-1, Math.min(1, sample)) * 0x7fff);

/** Converts sound that arrives in pieces to a lower sample rate. Every sample is the average of the ones that it replaces. */
export class Downsampler {
  private readonly step: number;
  private rest = new Float32Array(0);
  private at = 0; // where the next sample starts, counted in samples of the rest

  constructor(from: number, to: number) {
    this.step = Math.max(1, from / to);
  }

  feed(piece: Float32Array): Int16Array<ArrayBuffer> {
    const sound = new Float32Array(this.rest.length + piece.length);
    sound.set(this.rest);
    sound.set(piece, this.rest.length);
    const out = new Int16Array(Math.max(0, Math.floor((sound.length - this.at) / this.step)));
    for (let i = 0; i < out.length; i++) {
      const from = Math.floor(this.at);
      this.at += this.step;
      const part = sound.subarray(from, Math.max(from + 1, Math.floor(this.at)));
      out[i] = toNumber(part.reduce((sum, sample) => sum + sample, 0) / part.length);
    }
    const used = Math.floor(this.at);
    this.rest = sound.slice(used);
    this.at -= used;
    return out;
  }
}
