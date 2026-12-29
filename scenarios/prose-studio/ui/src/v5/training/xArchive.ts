import { bytes, type Row } from "./rows";
import { strings } from "../../consts/strings";
import { i18n } from "../../i18n";
const copy = strings.studioX;
function invalid(): never {
  throw new Error(i18n.t(copy.invalid));
}
function record(value: unknown): Row {
  if (!value || typeof value !== "object" || Array.isArray(value)) invalid();
  return value as Row;
}
async function readPart(file: File) {
  const text = new TextDecoder("utf8", { fatal: true }).decode(
    await file.arrayBuffer(),
  );
  const match = /^window\.YTD\.(account|tweets?)\.part(\d+)\s*=\s*/.exec(text);
  if (!match || (file.name === "account.js") !== (match[1] === "account"))
    invalid();
  let data: unknown;
  try {
    data = JSON.parse(text.slice(match[0].length).replace(/;\s*$/, ""));
  } catch {
    invalid();
  }
  if (!Array.isArray(data) || !data.length) invalid();
  return data as unknown[];
}
function id(data: Row, key: string) {
  const value = data[key + "_str"] ?? data[key];
  if (value == null) return undefined;
  if (
    typeof value === "string" ||
    (typeof value === "number" && Number.isSafeInteger(value))
  )
    return String(value);
  invalid();
}
function marked(v: unknown) {
  return !!v && v !== "false" && v !== "0";
}
// Keep the exclusion signals the collector needs, without copying nested posts,
// recipient details, account metadata, coordinates or arbitrary archive fields.
function extract(item: unknown) {
  const data = record(record(item).tweet);
  const tweet: Row = {};
  for (const key of [
    "id",
    "user_id",
    "author_id",
    "conversation_id",
    "in_reply_to_status_id",
  ])
    tweet[key + "_str"] = id(data, key);
  const user = data.user == null ? {} : record(data.user);
  if (typeof user.screen_name === "string" || user.screen_name == null)
    tweet.user = {
      id_str: id(user, "id"),
      screen_name: user.screen_name,
      protected: marked(user.protected),
    };
  else invalid();
  let omit = marked(user.protected);
  for (const key of [
    "private",
    "protected",
    "possibly_sensitive",
    "coauthor",
    "coauthors",
    "direct_message",
    "messageCreate",
    "recipient_id",
    "truncated",
    "note_tweet",
    "retweeted_status",
    "retweeted_status_id",
    "retweeted_status_id_str",
    "quoted_status",
    "quoted_status_id_str",
    "quoted_status_id",
    "is_quote_status",
  ]) {
    if (marked(data[key])) {
      tweet[key] = true;
      omit = true;
    }
  }
  if (
    marked(data.in_reply_to_user_id_str) ||
    marked(data.in_reply_to_screen_name)
  )
    tweet.in_reply_to_user_id_str = true;
  if (!omit) {
    if (typeof data.full_text === "string") tweet.full_text = data.full_text;
    if (typeof data.created_at === "string") tweet.created_at = data.created_at;
    if (data.display_text_range != null) {
      const range = data.display_text_range;
      if (
        !Array.isArray(range) ||
        range.length !== 2 ||
        !range.every((n) => typeof n === "string" || typeof n === "number")
      )
        invalid();
      tweet.display_text_range = range;
    }
    if (data.entities != null) {
      const urls = record(data.entities).urls ?? [];
      if (!Array.isArray(urls)) invalid();
      if (
        urls.some((url) =>
          String(record(url).expanded_url).toLowerCase().includes("/status/"),
        )
      )
        tweet.quoted_status = true;
    }
  }
  return { tweet };
}
export type Archive = Awaited<ReturnType<typeof readArchive>>;
export async function readArchive(files: File[]) {
  const account = files.find((f) => f.name === "account.js");
  const parts = files
    .filter((f) => /^(?:tweet|tweets(?:-part\d+)?)\.js$/.test(f.name))
    .sort((a, b) => a.name.localeCompare(b.name, "en", { numeric: true }));
  if (
    !account ||
    !parts.length ||
    parts.length + 1 !== files.length ||
    new Set(files.map((f) => f.name)).size !== files.length
  )
    invalid();
  if (files.reduce((n, f) => n + f.size, 0) > 64 * 1024 * 1024)
    throw new Error(i18n.t(copy.size));
  const accounts = await readPart(account);
  if (accounts.length !== 1) invalid();
  const { accountId, username } = record(record(accounts[0]).account);
  if (
    typeof accountId !== "string" ||
    !/^[1-9]\d{0,19}$/.test(accountId) ||
    typeof username !== "string" ||
    !/^\w{1,15}$/.test(username)
  )
    invalid();
  let page: { tweet: Row }[] = [];
  const pages = [page];
  let size = 0,
    count = 0;
  for (const file of parts) {
    for (const item of await readPart(file)) {
      const row = extract(item),
        length = bytes(row) + 1;
      if (length > 940000) invalid();
      if (page.length >= 500 || length + size > 940000) {
        if (pages.length >= 256) throw new Error(i18n.t(copy.size));
        page = [];
        pages.push(page);
        size = 0;
      }
      page.push(row);
      size += length;
      count++;
    }
  }
  return { accountId, publication: username.toLowerCase(), pages, count };
}
