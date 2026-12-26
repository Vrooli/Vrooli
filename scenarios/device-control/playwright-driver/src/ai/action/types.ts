import { z } from 'zod/v4';

const elementId = z.int().positive();
const coordinates = z.strictObject({ x: z.number().nonnegative(), y: z.number().nonnegative() });
const target = { elementId: elementId.optional(), coordinates: coordinates.optional() };
const direction = z.enum(['up', 'down', 'left', 'right']);

const action = z.discriminatedUnion('type', [
  z.strictObject({
    type: z.literal('click'), ...target, variant: z.enum(['left', 'right', 'double']).optional(),
  }),
  z.strictObject({
    type: z.literal('type'), elementId: elementId.optional(), text: z.string(), clearFirst: z.boolean().optional(),
  }),
  z.strictObject({ type: z.literal('scroll'), direction, amount: z.number().positive().optional() }),
  z.strictObject({ type: z.literal('navigate'), url: z.string().min(1) }),
  z.strictObject({ type: z.literal('hover'), ...target }),
  z.strictObject({ type: z.literal('select'), elementId, value: z.string() }),
  z.strictObject({
    type: z.literal('wait'), ms: z.int().min(0).max(30_000).optional(), selector: z.string().min(1).optional(),
  }),
  z.strictObject({
    type: z.literal('keypress'), key: z.string().min(1),
    modifiers: z.array(z.enum(['Control', 'Alt', 'Shift', 'Meta'])).max(4).optional(),
  }),
  z.strictObject({ type: z.literal('done'), result: z.string().optional() }),
  z.strictObject({
    type: z.literal('request_human'), reason: z.string().min(1), instructions: z.string().optional(),
    interventionType: z.enum(['captcha', 'verification', 'complex_interaction', 'login_required', 'other']),
  }),
]);

export type BrowserAction = z.infer<typeof action>;
type Action<K extends BrowserAction['type']> = Extract<BrowserAction, { type: K }>;
export type ClickAction = Action<'click'>;
export type TypeAction = Action<'type'>;
export type ScrollAction = Action<'scroll'>;
export type NavigateAction = Action<'navigate'>;
export type HoverAction = Action<'hover'>;
export type SelectAction = Action<'select'>;
export type WaitAction = Action<'wait'>;
export type KeyPressAction = Action<'keypress'>;
export type RequestHumanAction = Action<'request_human'>;

const envelope = z.strictObject({
  action, reasoning: z.string(), goalAchieved: z.boolean(), confidence: z.number().min(0).max(1),
});

// AI Gateway admits a bounded JSON Schema vocabulary without unions.
// Send the closed set of fields and discriminants and enforce each variant,
// including cross-field invariants, before dispatch.
function gatewaySchema(): string {
  const fields: z.ZodRawShape = {};
  const names = action.options.map(option => {
    const { type, ...argumentsShape } = option.shape;
    Object.assign(fields, argumentsShape);
    return type.value;
  });
  const descriptor = z.strictObject(fields).partial().extend({ type: z.enum(names) });
  const schema = z.toJSONSchema(envelope.extend({ action: descriptor }), { target: 'draft-7' });
  delete schema.$schema;
  return JSON.stringify(schema);
}

export const decisionSchema = gatewaySchema();
export const decision = envelope.refine(({ action, goalAchieved }) => {
  if (goalAchieved && action.type !== 'done') return false;
  switch (action.type) {
    case 'click':
    case 'hover':
      return (action.elementId === undefined) !== (action.coordinates === undefined);
    case 'wait':
      return action.ms === undefined || action.selector === undefined;
    case 'navigate':
      try {
        const url = new URL(action.url);
        return ['https:', 'http:'].includes(url.protocol) && !url.username && !url.password;
      } catch {
        return false;
      }
    default:
      return true;
  }
});
export type Decision = z.infer<typeof decision>;
