import "i18next";
import en from "./i18n/locales/en.json";

// Short structured messages go through t(). Labels from the tool manifest
// use useWords() and its generated, typed index. Keeping that catalog out of
// i18next's recursive key expansion avoids expanding over a thousand labels.
export type Translation = Omit<typeof en, "ui">;

declare module "i18next" {
  interface CustomTypeOptions {
    defaultNS: "translation";
    returnNull: false;
    resources: { translation: Translation };
  }
}
