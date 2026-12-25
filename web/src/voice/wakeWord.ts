const patience = 8000; // milliseconds between "hey kitchen" and the command

const plain = (text: string) => text.toLowerCase().replace(/[^\p{L}\p{N}]+/gu, " ").trim();

/** Finds commands in everything that is said near the microphone. */
export class WakeWord {
  private waitingUntil = 0;
  private readonly word: string;

  constructor(word: string) {
    this.word = plain(word);
  }

  /** Returns the command, an empty string when only the wake word was said, or undefined when nobody means us. */
  hear(sentence: string, now: number): string | undefined {
    const said = ` ${plain(sentence)} `;
    const at = this.word === "" ? -1 : said.lastIndexOf(` ${this.word} `);
    const waiting = now < this.waitingUntil;
    this.waitingUntil = 0;
    if (at < 0) return waiting && said.trim() !== "" ? said.trim() : undefined;
    const command = said.slice(at + this.word.length + 2).trim();
    if (command === "") this.waitingUntil = now + patience;
    return command;
  }
}
