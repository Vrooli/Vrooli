/**
 * Stands in for ActionDialogProvider: a test answers the person's question
 * through `window.confirm` and `window.prompt`.
 */
export const useActionDialogs = () => ({
  requestConfirmation: ({ message }: { message: string }) => Promise.resolve(window.confirm(message)),
  requestText: (title: string, _label: string, value?: string) => Promise.resolve(window.prompt(title, value)),
});
