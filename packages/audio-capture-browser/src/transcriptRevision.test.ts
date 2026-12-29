import { expect, it } from "vitest";
import { transcriptRevisionWarnings } from "./transcriptRevision";

it.each([
  ["Do not approve the order.", "Approve the order."],
  ["Send the invoice.", "Don't send the invoice."],
  ["We can’t release.", "We can release."],
  ["Never cancel.", "Cancel."],
  ["Do not send. Print.", "Send. Do not print."],
  ["There is no backup.", "There is a backup."],
])("flags a negative phrase in the revised span of %j", (before, after) => {
  expect(transcriptRevisionWarnings(before, after)).toEqual({ changedNegation: true });
});

it.each([
  ["Ship 16 units.", "Ship 60 units."],
  ["Ship sixteen units.", "Ship sixty units."],
  ["Meet at 9:15.", "Meet at 9:50."],
  ["Use −4 degrees.", "Use 4 degrees."],
  ["Use minus 4 degrees.", "Use 4 degrees."],
  ["Use positive 4 degrees.", "Use negative 4 degrees."],
  ["Invoice 008.", "Invoice 8."],
  ["Apply 3.5%.", "Apply 35%."],
  ["Apply 35%.", "Apply 35."],
  ["Only .5", "Only 5"],
  ["رقم ٤٥", "رقم ٤٦"],
  ["１２時に", "２時に"],
  ["Order A16", "Order A"],
  ["Do not send two.", "Do not send."],
  ["Keep the door open.", "Keep the 2 doors open."],
])("flags the revised quantity in %j", (before, after) => {
  expect(transcriptRevisionWarnings(before, after)).toEqual({ changedNumber: true });
});

it.each([
  ["", "Do not approve."],
  ["Do not approve.", ""],
  ["Don't pay 12.", "DON’T pay １２!"],
  ["Please reserve 8 seats.", "Please reserve eight seats."],
  ["Pay twenty-six dollars.", "Pay 26 dollars."],
  ["Do not pay", "Do not pay 16 euros."],
  ["First.", "First. Never send 16."],
  ["Wait, please.", "Wait for me instead."],
  ["Don't open 2 files.", "Don't close 2 files."],
  ["He hurt his REST.", "He hurt his wrist."],
  ["Notebook tone", "Notebook tones."],
])("accepts an ordinary completion of %j", (before, after) => {
  expect(transcriptRevisionWarnings(before, after)).toBeNull();
});
