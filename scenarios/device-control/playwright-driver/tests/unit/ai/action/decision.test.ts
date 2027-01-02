import { decision, decisionSchema } from '../../../../src/ai/action/types';

const choices = [
  { type: 'click', elementId: 1 },
  { type: 'hover', coordinates: { x: 0, y: 40 } },
  { type: 'type', text: 'Keep click(3) as plain text 🚀' },
  { type: 'scroll', direction: 'down' },
  { type: 'navigate', url: 'https://example.test/a' },
  { type: 'select', elementId: 2, value: 'B' },
  { type: 'wait', ms: 0 },
  { type: 'keypress', key: 'Enter', modifiers: ['Shift'] },
  { type: 'request_human', reason: 'Account consent required', interventionType: 'verification' },
  { type: 'done' },
];

const verdict = { reasoning: 'Observed', confidence: 0.8, goalAchieved: false };

describe('model decision contract', () => {
  it.each(choices)('preserves the typed $type payload', action => {
    const input = { ...verdict, action };
    expect(decision.parse(input)).toStrictEqual(input);
  });

  it('advertises every supported action within the gateway schema vocabulary', () => {
    const schema = JSON.parse(decisionSchema) as {
      properties: { action: { properties: { type: { enum: string[] } } } };
    };
    expect(schema.properties.action.properties.type.enum.sort()).toEqual(choices.map(item => item.type).sort());
    expect(decisionSchema).not.toMatch(/"oneOf"|"anyOf"|"\$ref"|"format"/);
  });

  it.each([
    { type: 'click' }, { type: 'click', elementId: -1 },
    { type: 'click', elementId: 2, coordinates: { x: 3, y: 4 } },
    { type: 'hover', coordinates: { x: 0 } },
    { type: 'type' }, { type: 'type', text: 'do not log', selector: '.arbitrary' },
    { type: 'scroll', direction: 'diagonal' },
    { type: 'navigate', url: 'not a destination' },
    { type: 'navigate', url: 'https://user:private@example.test/' },
    { type: 'select', elementId: 1 }, { type: 'keypress', modifiers: [] },
    { type: 'wait', ms: 99999999 }, { type: 'wait', ms: 20, selector: 'button' },
    { type: 'request_human' }, { type: 'done', success: true },
  ])('refuses an invalid $type before dispatch', action => {
    expect(decision.safeParse({ ...verdict, action }).success).toBe(false);
  });

  it('reserves a successful terminal verdict for done', () => {
    const input = { ...verdict, goalAchieved: true };
    expect(decision.safeParse({ ...input, action: { type: 'done' } }).success).toBe(true);
    for (const action of choices.filter(item => item.type !== 'done')) {
      expect(decision.safeParse({ ...input, action }).success).toBe(false);
    }
  });
});
