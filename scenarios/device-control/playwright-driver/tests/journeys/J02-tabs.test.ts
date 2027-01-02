import { randomUUID } from 'node:crypto';
import { once } from 'node:events';
import { createServer } from 'node:http';
import { join } from 'node:path';
import { ExecutionStatus } from '@vrooli/proto-types/browser-automation-studio/v1/base/shared_pb';
import { WorkflowsService } from '@vrooli/proto-types/browser-automation-studio/v1/api/service_pb';
import { ProjectsService } from '@vrooli/proto-types/browser-automation-studio/v1/projects/project_pb';
import { GenerateWorkflowResponseSchema } from '@vrooli/proto-types/browser-automation-studio/v1/recording/session_pb';
import { apiRoute, env, rest, rpc, withJourneyResources } from './support';
import { ClickJournal, openRecording } from './journal';

describe('[REQ:BAS-RH-J02] alternating tabs in a saved recording', () => {
  it('keeps identical selectors bound to the intended page during fresh playback', () =>
    withJourneyResources(async (resources) => {
      const effects: string[] = [];
      const fixture = createServer((request, response) => {
        if (
          request.method === 'POST' &&
          ['/effect/main', '/effect/other'].includes(request.url ?? '')
        ) {
          effects.push(request.url === '/effect/main' ? 'main' : 'other');
          response.writeHead(204).end();
          return;
        }
        if (request.url !== '/main' && request.url !== '/other') {
          response.writeHead(404).end();
          return;
        }
        response.writeHead(200, { 'Content-Type': 'text/html' }).end(
          `<!doctype html><button id="same" style="position:absolute;left:20px;top:20px;width:160px;height:60px"
            onclick="fetch('/effect'+location.pathname,{method:'POST'})">Press</button>`
        );
      });
      fixture.listen(0, '127.0.0.1');
      await once(fixture, 'listening');
      resources.add(
        'close tab fixture',
        () => new Promise<void>((resolve) => fixture.close(() => resolve()))
      );
      const address = fixture.address();
      if (!address || typeof address === 'string') throw new Error('Expected local fixture port');
      const origin = `http://127.0.0.1:${address.port}`;
      const recording = await openRecording(resources, `${origin}/main`);
      const pages = `${recording.path}/pages`;
      const main = await apiRoute<{ activePageId: string }>(pages);
      expect(main.activePageId).toBeTruthy();
      await recording.click();
      const other = await apiRoute<{ activePageId: string }>(pages, { url: `${origin}/other` });
      expect(other.activePageId).not.toBe(main.activePageId);
      await recording.click();
      await apiRoute(`${pages}/${main.activePageId}/activate`, {});
      await recording.click();
      await recording.stop();
      const clicks = await new ClickJournal(recording.path, 2).read();
      expect(clicks.map((row) => row.pageId)).toEqual([
        main.activePageId,
        other.activePageId,
        main.activePageId,
      ]);
      expect(clicks.every((row) => row.selector === '#same')).toBe(true);
      const expected = ['main', 'other', 'main'];
      expect(effects).toEqual(expected);

      const { project } = await rpc(ProjectsService.method.createProject, {
        name: 'Tabs',
        folderPath: join(env.projects, randomUUID()),
      });
      if (!project?.id) throw new Error('Project was not created');
      const generated = await rest(
        GenerateWorkflowResponseSchema,
        `${recording.path}/generate-workflow`,
        { project_id: project.id, name: 'Alternate tabs' }
      );
      const run = await rpc(WorkflowsService.method.executeWorkflow, {
        workflowId: generated.workflowId,
        waitForCompletion: true,
      });
      expect(run.status).toBe(ExecutionStatus.COMPLETED);
      expect(effects).toEqual([...expected, ...expected]);
    }));
});
