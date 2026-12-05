# Keyboard Node

`[REQ:BAS-NODE-KEYBOARD-DISPATCH]` sends key actions to the active page with modifiers for form input and keyboard navigation.

## Configuration

| Field | Description | Required | Notes |
| --- | --- | --- | --- |
| **Keys** | `keys[]` values (`Enter`, `a`, `ArrowDown`, etc.) | Yes | Use plural `keys[]`; V1 rejects legacy singular `key`.
| **Action** | `press`, `down`, or `up` | No | Defaults to `press`.
| **Modifiers** | Ctrl, Shift, Alt, Meta toggles | No | Multiple modifiers are supported. |

V1 validation accepts a nonblank `sequence`, but the workflow compiler does not map it into keyboard action parameters.
Use `keys[]` for executable workflows; treat `sequence` as unsupported until its compiler contract is resolved.

## Runtime Behavior

1. The validator checks keyboard inputs. The compiler maps `keys[]`, `action`, and modifiers into the typed action.
2. The Playwright driver applies modifiers and performs the press, key-down, or key-up action.
3. Execution artifacts capture keys, action, and modifiers for debugging.

## Example

```json
{
  "type": "keyboard",
  "data": {
    "keys": ["Tab"],
    "action": "press",
    "modifiers": ["shift"]
  }
}
```

## Tips

- Chain keyboard nodes for longer sequences. Use a Shortcut node for common combinations such as Shift+Tab.
- When testing accessibility, use keyboard nodes to navigate between elements instead of clicks.
- Keyboard nodes have no selector field; use a Focus node first when the target element must be explicit.

## Related Nodes

- **Shortcut** – Higher-level combos for productivity commands.
- **Focus** – Set the target element before sending keys.
- **Type** – Use for text entry, then keyboard nodes for navigation.
