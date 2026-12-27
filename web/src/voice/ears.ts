const second = 16_000; // samples
const before = 1.2 * second; // kept in front of a sentence, whose first sound is often quiet
const longest = 10 * second; // of a sentence that nobody has listened to yet
const pause = 0.9 * second; // ends a sentence
const enough = 0.17 * second; // a shorter sound is a knock and not a word
const silent = 0.008; // of the loudest possible sound; a quieter room is no reason to listen more closely

/** How loud a piece of sound is, from 0 to 1. */
export const loudness = (sound: Int16Array) => Math.sqrt(sound.reduce((sum, sample) => sum + sample * sample, 0) / Math.max(1, sound.length)) / 0x8000;

/**
 * Notices on the device when somebody starts to talk, so that nothing leaves it before that. What sounds the same all the time, like a fan or
 * a boiling pot, becomes part of the silence after some seconds.
 */
export class Ears {
  /** Somebody is talking right now. */
  talking = false;
  private pieces: Int16Array<ArrayBuffer>[] = [];
  private length = 0;
  private room = silent; // how loud it is when nobody talks
  private loud = 0;
  private quiet = 0;

  hear(sound: Int16Array<ArrayBuffer>) {
    const level = loudness(sound);
    if (level > Math.max(silent, this.room * 2.5)) {
      this.loud += sound.length;
      this.quiet = 0;
    } else {
      this.quiet += sound.length;
      if (this.quiet > pause / 4) this.loud = 0;
    }
    if (this.loud >= enough) this.talking = true;
    if (this.quiet >= pause) this.talking = false;
    this.room += (level - this.room) * (level < this.room ? 0.3 : 0.005);

    this.pieces.push(sound);
    this.length += sound.length;
    while (this.length - (this.pieces[0]?.length ?? 0) >= (this.talking ? longest : before)) this.length -= this.pieces.shift()?.length ?? 0;
  }

  /** The sentence that somebody is saying, or the last moment. */
  recent = () => [...this.pieces];
}
