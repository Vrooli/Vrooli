import { action, env, runAction, withLeases } from './support';

describe('[REQ:BAS-RH-J03] same selector across tabs and frames', () => {
  it('given identical controls in a frame and a second tab, when each is selected, then the matching document receives the click', () =>
    withLeases(async (open) => {
      const lease = await open();
      const activate = async (route: string) => {
        const click = await runAction(
          lease,
          action('click', { selector: 'button', timeoutMs: 3000 })
        );
        expect(click.selectorMatchCount).toBe(1);
        expect(click.elementBoundingBox?.width).toBeGreaterThan(0);
        await runAction(
          lease,
          action('wait', { selector: `body[data-clicked="${route}"] button`, timeoutMs: 3000 })
        );
      };
      await runAction(lease, action('navigate', { url: `${env.fixture}/frames` }));
      await runAction(
        lease,
        action('frame-switch', { action: 'enter', selector: '#fixture-frame' })
      );
      await activate('/frame-child');
      await runAction(lease, action('frame-switch', { action: 'exit' }));
      await runAction(lease, action('tab-switch', { action: 'open', url: `${env.fixture}/same` }));
      await activate('/same');
    }));
});
