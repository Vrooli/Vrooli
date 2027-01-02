import type { Computer } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";

/** The computer this product runs on. */
export const LOCAL = "local";

/** Another computer answered than the one we asked. Nothing of such an answer is shown. */
export class WrongComputerError extends Error {
  constructor(readonly asked: string, readonly answered: string) {
    super(`asked ${asked}, ${answered || "a computer without a name"} answered`);
    this.name = "WrongComputerError";
  }
}

/** Lets an answer through only when it comes from the computer that was asked. */
export const ownAnswer = (target: string) => <T extends { computer?: Computer }>(answer: T): T => {
  if (answer.computer?.target !== target) throw new WrongComputerError(target, answer.computer?.target ?? "");
  // The proxy retargets the reply. A remote computer must also identify itself.
  if (target !== LOCAL && answer.computer.id !== target) throw new WrongComputerError(target, answer.computer.id);
  return answer;
};
