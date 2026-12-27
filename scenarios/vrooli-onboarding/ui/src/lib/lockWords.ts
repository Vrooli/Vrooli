const LETTERS = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";

/** Words that lock a file of keys: six groups of four. 32 divides 256, so every letter is as likely as any other: 120 bits. */
export const lockWords = (): string => Array.from(crypto.getRandomValues(new Uint8Array(24)), (byte) => LETTERS[byte % 32]).join("").replace(/.{4}(?=.)/g, "$&-");
