import { create } from "@bufbuild/protobuf";
import { AskSchema } from "@vrooli/proto-types/notification-hub/v1/conversations/conversations_pb";
import { expect, it } from "vitest";
import { matchesReceipt } from "./receipt";
import type { AskAttempt } from "./draftStore";

const file = { name:"draft", mediaType:"text/plain", sha256:"ab", sizeBytes:2 };
const attempt: AskAttempt = {
  subject:"owner", revision:2, answer:"approve", note:"Yes",
  responses:[{questionId:"when",selected:["now"],text:"",sections:[]}],
  attachmentNotes:[{attachment:"brief",path:"",note:"Keep"}],
  changes:{draft:{title:"Hello",pages:[1,2]}}, images:[file], attachments:[file],
};
const current = create(AskSchema, {
  state:"answered", revisionCount:2, answer:"approve", note:"Yes",
  responses:attempt.responses, attachmentNotes:attempt.attachmentNotes,
  answerChanges:{draft:{pages:[1,2],title:"Hello"}},
  answerImages:[{...file,sizeBytes:2n}], answerAttachments:[{...file,sizeBytes:2n}],
});

it("recognizes matching evidence independently of JSON object key order", () => {
  expect(matchesReceipt(current, attempt)).toBe(true);
});
it.each([
  {revision:1}, {revision:undefined}, {note:""}, {answer:"reject"},
  {responses:[]}, {attachmentNotes:[]}, {images:[]}, {attachments:[{...file,sha256:"cd"}]},
  {changes:{draft:{pages:[2,1],title:"Hello"}}},
])("does not confirm a different answer %o", change => {
  expect(matchesReceipt(current, {...attempt,...change})).toBe(false);
});
