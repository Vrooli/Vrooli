/**
 * A `t()` stand-in for unit tests of pure copy builders: it returns the call's
 * `defaultValue` with `{{name}}` placeholders filled, so a test asserts the
 * English a person reads without booting i18next. Unlike `interp`, a missing
 * variable renders empty, because builders legitimately omit optional values.
 */
export const translateStub = (key: string, options?: Record<string, unknown>): string => {
  const template = typeof options?.defaultValue === "string" ? options.defaultValue : key;
  return template.replace(/\{\{(\w+)\}\}/g, (_match, name: string) => {
    const value = options?.[name];
    return typeof value === "string" || typeof value === "number" ? String(value) : "";
  });
};
