import { ActionType } from '@vrooli/proto-types/browser-automation-studio/v1/actions/action_pb';

// Dispatcher names are derived from the protocol. Upload uses the same
// compact spelling as the workflow preflight capability.
const names = new Map<ActionType, string>();
for (const action of Object.values(ActionType)) {
  if (typeof action === 'number' && action !== ActionType.UNSPECIFIED) {
    names.set(
      action,
      action === ActionType.UPLOAD_FILE
        ? 'uploadfile'
        : ActionType[action].toLowerCase().replaceAll('_', '-')
    );
  }
}

export function actionTypeToString(type: ActionType): string {
  return names.get(type) ?? 'unknown';
}
