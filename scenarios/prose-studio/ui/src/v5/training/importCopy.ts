import { i18n } from "../../i18n";

/**
 * Dedicated copy for corpus document import. Keeping these labels beside the
 * feature avoids cross-lane churn in the shared string registry while still
 * providing translated text for every supported locale.
 */
export type ImportCopy = {
  description: string;
  rightsLegend: string;
  rightsLabel: string;
  chooseRights: string;
  rightsOwn: string;
  rightsPermission: string;
  rightsUnknown: string;
  rightsHint: string;
  unknownRightsHint: string;
  authorLabel: string;
  evidenceLabel: string;
  chooseRightsError: string;
  authorError: string;
  evidenceError: string;
  readingFile: string;
  issuesTitle: string;
  rowLabel: string;
  sourceLabel: string;
  excerptLabel: string;
  duplicateSource: string;
  duplicateText: string;
  sharedPassage: string;
  splitConflict: string;
  fileTooLarge: string;
  unsupported: string;
  documentFailed: string;
  documentEmpty: string;
  epubInvalid: string;
  epubUnsafe: string;
  epubEmpty: string;
  epubUnsupported: string;
};

const en: ImportCopy = {
  description:
    "Add Word, PDF, EPUB, Markdown, text or JSONL files. One document per file. Extracted text keeps paragraph boundaries; headers, footers, images, comments and layout are omitted. Every copy starts excluded and needs review before training.",
  rightsLegend: "Rights declaration",
  rightsLabel: "Rights for these files",
  chooseRights: "Choose rights…",
  rightsOwn: "My own work",
  rightsPermission: "Explicit permission",
  rightsUnknown: "Unknown — keep excluded",
  rightsHint:
    "Imported copies always start excluded. Record a truthful declaration now; training still requires author, evidence and local permission on each sample.",
  unknownRightsHint:
    "Unknown rights stay excluded. Do not enable training or inference until you can show permission.",
  authorLabel: "Author or attribution",
  evidenceLabel: "Permission evidence",
  chooseRightsError: "Choose a rights declaration before staging these files.",
  authorError: "Record the author or attribution for this declaration.",
  evidenceError:
    "Record reviewable evidence for explicit permission before importing.",
  readingFile: "Reading file",
  issuesTitle: "Preview issues",
  rowLabel: "Row",
  sourceLabel: "Source",
  excerptLabel: "Excerpt",
  duplicateSource: "Same source ID appears more than once.",
  duplicateText: "Another row contains the same text.",
  sharedPassage: "A passage is shared with another row.",
  splitConflict: "Related rows assign contradictory Train and Hold out sides.",
  fileTooLarge: "Choose a document under 20 MB.",
  unsupported:
    "Choose TXT, Markdown, JSONL, Word, PDF or EPUB files.",
  documentFailed: "Could not read this document.",
  documentEmpty:
    "No editable text found. Extract text from the scan or repair the document first.",
  epubInvalid: "This EPUB archive is unreadable or incomplete.",
  epubUnsafe: "This EPUB archive failed safety checks.",
  epubEmpty: "No readable chapters were found in this EPUB.",
  epubUnsupported: "This EPUB uses an unsupported compression method.",
};

const ja: ImportCopy = {
  description:
    "Word、PDF、EPUB、Markdown、テキスト、JSONL ファイルを追加します。1 ファイルにつき 1 文書です。抽出したテキストは段落境界を保ちます。ヘッダー、フッター、画像、コメント、レイアウトは取り込みません。すべてのコピーは除外状態で始まり、学習前に確認が必要です。",
  rightsLegend: "権利の申告",
  rightsLabel: "これらのファイルの権利",
  chooseRights: "権利を選択…",
  rightsOwn: "自分の作品",
  rightsPermission: "明示的な許可",
  rightsUnknown: "不明 — 除外のまま",
  rightsHint:
    "取り込んだコピーは常に除外状態で始まります。今は正直な申告を記録してください。学習には各サンプルの著者、根拠、ローカル利用許可が別途必要です。",
  unknownRightsHint:
    "権利が不明なものは除外のままです。権利を示せるまで学習や推論を有効にしないでください。",
  authorLabel: "著者または帰属",
  evidenceLabel: "許可の根拠",
  chooseRightsError: "ファイルをステージする前に権利の申告を選択してください。",
  authorError: "この申告の著者または帰属を記録してください。",
  evidenceError: "取り込む前に明示的な許可の確認可能な根拠を記録してください。",
  readingFile: "ファイルを読み込み中",
  issuesTitle: "プレビューの問題",
  rowLabel: "行",
  sourceLabel: "ソース",
  excerptLabel: "抜粋",
  duplicateSource: "同じソース ID が複数回含まれています。",
  duplicateText: "別の行に同じテキストがあります。",
  sharedPassage: "別の行と共通する段落があります。",
  splitConflict: "関連する行が学習と検証で矛盾する割り当てです。",
  fileTooLarge: "20 MB 未満の文書を選択してください。",
  unsupported:
    "TXT、Markdown、JSONL、Word、PDF、EPUB ファイルを選択してください。",
  documentFailed: "この文書を読み込めませんでした。",
  documentEmpty:
    "編集可能なテキストが見つかりません。先にスキャンからテキストを抽出するか文書を修復してください。",
  epubInvalid: "この EPUB アーカイブは読めないか不完全です。",
  epubUnsafe: "この EPUB アーカイブは安全チェックに失敗しました。",
  epubEmpty: "この EPUB に読み取れる章が見つかりません。",
  epubUnsupported: "この EPUB は未対応の圧縮方式を使用しています。",
};

const ar: ImportCopy = {
  description:
    "أضف ملفات Word أو PDF أو EPUB أو Markdown أو نص أو JSONL. مستند واحد لكل ملف. يحافظ النص المستخرج على حدود الفقرات؛ وتُحذف الرؤوس والتذييلات والصور والتعليقات والتنسيق. تبدأ كل نسخة مستبعدة وتحتاج إلى مراجعة قبل التدريب.",
  rightsLegend: "إقرار الحقوق",
  rightsLabel: "حقوق هذه الملفات",
  chooseRights: "اختر الحقوق…",
  rightsOwn: "عملي الخاص",
  rightsPermission: "إذن صريح",
  rightsUnknown: "غير معروف — يبقى مستبعدًا",
  rightsHint:
    "تبقى النسخ المستوردة مستبعدة دائمًا. سجّل إقرارًا صادقًا الآن؛ لا يزال التدريب يتطلب المؤلف والدليل وإذن الاستخدام المحلي لكل عينة.",
  unknownRightsHint:
    "تبقى الحقوق غير المعروفة مستبعدة. لا تفعّل التدريب أو الاستدلال حتى تتمكن من إثبات الإذن.",
  authorLabel: "المؤلف أو النسبة",
  evidenceLabel: "دليل الإذن",
  chooseRightsError: "اختر إقرار الحقوق قبل تجهيز هذه الملفات.",
  authorError: "سجّل المؤلف أو النسبة لهذا الإقرار.",
  evidenceError: "سجّل دليلًا قابلًا للمراجعة للإذن الصريح قبل الاستيراد.",
  readingFile: "قراءة الملف",
  issuesTitle: "مشكلات المعاينة",
  rowLabel: "الصف",
  sourceLabel: "المصدر",
  excerptLabel: "مقتطف",
  duplicateSource: "يظهر معرّف المصدر نفسه أكثر من مرة.",
  duplicateText: "يحتوي صف آخر على النص نفسه.",
  sharedPassage: "توجد فقرة مشتركة مع صف آخر.",
  splitConflict: "صفوف مرتبطة تعيّن جانبي التدريب والتحقق بشكل متناقض.",
  fileTooLarge: "اختر مستندًا أقل من 20 ميغابايت.",
  unsupported: "اختر ملفات TXT أو Markdown أو JSONL أو Word أو PDF أو EPUB.",
  documentFailed: "تعذّرت قراءة هذا المستند.",
  documentEmpty:
    "لم يُعثر على نص قابل للتحرير. استخرج النص من النسخة الممسوحة أو أصلح المستند أولًا.",
  epubInvalid: "أرشيف EPUB غير قابل للقراءة أو غير مكتمل.",
  epubUnsafe: "فشل أرشيف EPUB في فحوصات السلامة.",
  epubEmpty: "لم تُعثر على فصول قابلة للقراءة في هذا EPUB.",
  epubUnsupported: "يستخدم هذا EPUB طريقة ضغط غير مدعومة.",
};

export function importCopy(language = i18n.language): ImportCopy {
  const code = language.split("-")[0]?.toLowerCase();
  if (code === "ja") return ja;
  if (code === "ar") return ar;
  return en;
}
