export const GOAL_KERNEL_LIMIT = 600;
export const STANCE_MESSAGE_LIMIT = 3500;
const KERNEL_STANCE_FRAGMENT_LENGTH = 150;
const MIN_KERNEL_STANCE_FRAGMENT_LENGTH = 20;

/** @param {{ destination: string, stance: string, charterPath: string }} input */
export function buildGoalBrief(input) {
  const destination = input.destination.trim();
  const charterPath = input.charterPath.trim();
  const stance = input.stance;
  const fragment = Array.from(stance).slice(0, KERNEL_STANCE_FRAGMENT_LENGTH).join("");
  const stanceMessage = [
    `Stance for this handoff, in the operator's words: "${stance}"`,
    `Destination: ${destination}.`,
    `Charter: ${charterPath}. Re-read it at every unit start and after every compaction; it holds the method, proof, boundary and budget, and it wins over your recent units as the template.`,
  ].join("\n");
  const kernel = `Work until this verified end state is true: ${destination}. Stance: "${fragment}". Charter: ${charterPath}. Re-read it at every unit start and after compaction. One unit per turn.`;
  const message = `${stanceMessage}\n\nNative goal kernel to set:\n${kernel}`;
  return { ...input, stanceMessage, kernel, message };
}

/** @param {{ destination: string, stance: string, charterPath: string, stanceMessage: string, kernel: string, message: string }} draft */
export function validateGoalBrief(draft) {
  const errors = [];
  const destination = draft.destination.trim();
  const charterPath = draft.charterPath.trim();
  if (!destination) errors.push("Add the future destination.");
  if (/[\r\n]/u.test(destination)) errors.push("Keep the destination on one line.");
  if (!draft.stance) errors.push("Add the exact operator stance.");
  if (!charterPath) errors.push("Add the durable charter path.");
  if (draft.stance && !draft.stanceMessage.includes(draft.stance)) errors.push("The stance message changed the exact stance.");
  if (Array.from(draft.kernel).length > GOAL_KERNEL_LIMIT) errors.push(`Kernel is longer than ${GOAL_KERNEL_LIMIT} characters.`);
  if (Array.from(draft.stanceMessage).length > STANCE_MESSAGE_LIMIT) errors.push(`Stance message is longer than ${STANCE_MESSAGE_LIMIT} characters.`);
  if (charterPath && !draft.kernel.includes(charterPath)) errors.push("Kernel is missing the charter path.");
  if (draft.stance && longestCommonSubstring(draft.stance, draft.kernel) < Math.min(MIN_KERNEL_STANCE_FRAGMENT_LENGTH, Array.from(draft.stance).length)) {
    errors.push("Kernel must carry a contiguous verbatim stance fragment.");
  }
  return errors;
}

function longestCommonSubstring(left, right) {
  const leftChars = Array.from(left);
  const rightChars = Array.from(right);
  let previous = new Array(rightChars.length + 1).fill(0);
  let longest = 0;
  for (const char of leftChars) {
    const current = new Array(rightChars.length + 1).fill(0);
    for (let index = 1; index <= rightChars.length; index += 1) {
      if (char === rightChars[index - 1]) {
        current[index] = (previous[index - 1] ?? 0) + 1;
        longest = Math.max(longest, current[index] ?? 0);
      }
    }
    previous = current;
  }
  return longest;
}

/** The current compaction transport accepts one line, bounded by UTF-8 bytes. */
export function pinnedStanceError(stance, maxBytes) {
  if (stance.trim() === "") return "Pin a non-empty stance.";
  if (/[\r\n]/u.test(stance)) return "The current compaction path accepts one line.";
  if (new TextEncoder().encode(stance).byteLength > maxBytes) return `Stance is longer than the ${maxBytes}-byte transport limit.`;
  return null;
}
