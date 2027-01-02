export const defaultModel = "gateway/local";
export const supportsWebSearch = (model: string) => !model.startsWith("gateway/");
