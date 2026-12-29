export interface RemoteTypingSink {
  text(text: string): void;
  backspace(): void;
  enter(): void;
}

/**
 * Turn a change in the local keyboard mirror into remote key actions. The
 * mirror starts empty, so appending text streams characters immediately and
 * editing sends only the delete/enter operations needed to match it.
 */
export function syncRemoteTyping(previous: string, next: string, sink: RemoteTypingSink) {
  if (previous === next) return;
  const before = Array.from(previous);
  const after = Array.from(next);
  let prefix = 0;
  while (prefix < before.length && prefix < after.length && before[prefix] === after[prefix]) prefix++;
  for (let index = prefix; index < before.length; index++) sink.backspace();
  let text = "";
  const flush = () => {
    if (!text) return;
    sink.text(text);
    text = "";
  };
  for (const character of after.slice(prefix)) {
    if (character === "\r") continue;
    if (character === "\n") {
      flush();
      sink.enter();
    } else {
      text += character;
    }
  }
  flush();
}
