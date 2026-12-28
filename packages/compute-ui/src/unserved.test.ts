import { Code, ConnectError, createClient, createRouterTransport } from '@connectrpc/connect';
import { TaskService } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import { describe, expect, it } from 'vitest';
import { withoutUnserved } from './unserved.js';

function olderApp(code = Code.Unimplemented) {
  const app = { asked: 0, updated: false, now: 0 };
  const answer = () => {
    app.asked += 1;
    if (!app.updated) throw new ConnectError('404 page not found', code);
    return {};
  };
  const transport = createRouterTransport(({ service }) => { service(TaskService, { listKinds: answer, listTasks: answer, planTask: answer }); });
  return { app, tasks: createClient(TaskService, withoutUnserved(transport, () => app.now)) };
}

describe('an app that is older than the page', () => {
  it('is asked once, and again after some minutes, when it may have been updated', async () => {
    const { app, tasks } = olderApp();
    for (let i = 0; i < 5; i += 1) await expect(tasks.listKinds({})).rejects.toMatchObject({ code: Code.Unimplemented });
    expect(app.asked).toBe(1);
    app.updated = true;
    app.now = 5 * 60_000;
    await expect(tasks.listKinds({})).resolves.toBeDefined();
    await tasks.listKinds({});
    expect(app.asked).toBe(3);
  });

  it('still gets what it does have, and every press', async () => {
    const { app, tasks } = olderApp();
    await expect(tasks.listKinds({})).rejects.toThrow();
    await expect(tasks.listTasks({})).rejects.toThrow();
    await expect(tasks.planTask({})).rejects.toThrow();
    await expect(tasks.planTask({})).rejects.toThrow();
    expect(app.asked).toBe(4);
  });

  it('is asked every time when it is only away', async () => {
    const { app, tasks } = olderApp(Code.Unavailable);
    await expect(tasks.listKinds({})).rejects.toThrow();
    await expect(tasks.listKinds({})).rejects.toThrow();
    expect(app.asked).toBe(2);
  });
});
