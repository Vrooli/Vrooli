import { ClickJournal, openRecording } from './journal';
import { env, fixtureAfter, fixtureState, withJourneyResources } from './support';

describe('[REQ:BAS-RH-J30] simultaneous recording isolation', () => {
  it('attributes identical controls to independent journals and continues after one stops', () =>
    withJourneyResources(async (resources) => {
      const previous = (await fixtureState()).effects.length;
      const first = await openRecording(resources, `${env.fixture}/`);
      const second = await openRecording(resources, `${env.fixture}/`);
      expect(first.path).not.toBe(second.path);
      await Promise.all([first.click(), second.click()]);
      await first.stop();
      await second.click();
      await second.stop();

      const [left, right] = await Promise.all([
        new ClickJournal(first.path).read(),
        new ClickJournal(second.path).read(),
      ]);
      expect(left).toHaveLength(1);
      expect(right).toHaveLength(2);
      if (!left[0] || !right[0] || !right[1]) throw new Error('Missing recorded click');
      expect(left[0].pageId).toBeTruthy();
      expect(right[0].pageId).toBeTruthy();
      expect(right[0].pageId).not.toBe(left[0].pageId);
      expect(right[1].pageId).toBe(right[0].pageId);
      expect(new Set([left[0].id, right[0].id, right[1].id]).size).toBe(3);
      const current = (await fixtureAfter('effect', previous + 2)).effects.slice(previous);
      expect(current).toHaveLength(3);
      if (!current[0] || !current[1] || !current[2])
        throw new Error('Missing independent fixture effect');
      expect(current[0].context).not.toBe(current[1].context);
      expect([current[0].context, current[1].context]).toContain(current[2].context);
    }));
});
