import { type JsonValue, create, toJson, toJsonString } from '@bufbuild/protobuf';
import { join } from 'node:path';
import { randomUUID } from 'node:crypto';
import { ActionType } from '@vrooli/proto-types/browser-automation-studio/v1/actions/action_pb';
import {
  ExecutionStatus,
  RecordingSource,
  StepStatus,
} from '@vrooli/proto-types/browser-automation-studio/v1/base/shared_pb';
import {
  ExecutionsService,
  WorkflowsService,
} from '@vrooli/proto-types/browser-automation-studio/v1/api/service_pb';
import { ProjectsService } from '@vrooli/proto-types/browser-automation-studio/v1/projects/project_pb';
import {
  GenerateWorkflowRequestSchema,
  GenerateWorkflowResponseSchema,
  GetActionsResponseSchema,
  RecordingStatusResponseSchema,
} from '@vrooli/proto-types/browser-automation-studio/v1/recording/session_pb';
import type { TimelineEntry } from '@vrooli/proto-types/browser-automation-studio/v1/timeline/entry_pb';
import type { InputRequest } from '../../src/routes/record-mode/types';
import {
  apiRoute,
  env,
  fixtureAfter,
  fixtureInput,
  fixtureState,
  rest,
  rpc,
  target,
  withJourneyResources,
} from './support';
import { openRecording } from './journal';

const FINAL = 'journey-edit-' + randomUUID();
const REPLAY = 'journey-run-' + randomUUID();
const fieldIs = (value: string, context?: string): ReturnType<typeof fixtureInput> =>
  fixtureInput(
    (input) => input.value === value && (context === undefined || input.context === context)
  );

/** Passive capture through the API owner: every edit waits on the fixture's own observation, never a sleep. */
async function editFixture(path: string): Promise<void> {
  const input = (request: Omit<InputRequest, 'execution_id' | 'lease_id'>): Promise<unknown> =>
    apiRoute(`${path}/input`, request);
  const click = (name: Parameters<typeof target>[0]): Promise<unknown> =>
    input({ type: 'pointer', action: 'click', button: 'left', ...target(name) });
  const key = (name: string, modifiers?: string[]): Promise<unknown> =>
    input({ type: 'keyboard', key: name, modifiers });

  await click('input');
  await input({ type: 'keyboard', text: 'typed first' });
  await key('a', ['Control']);
  await input({ type: 'keyboard', text: 'replacement' });
  await fieldIs('replacement');
  await key('Home');
  await key('ArrowRight', ['Shift']);
  await key('ArrowRight', ['Shift']);
  await key('Backspace');
  await fieldIs('placement');
  await click('paste');
  await fieldIs('pasted value');
  await click('compose');
  await fieldIs('東京');
  await click('input');
  await key('a', ['Control']);
  await key('Backspace');
  await fieldIs('');
  await input({ type: 'keyboard', text: FINAL });
  await fieldIs(FINAL);
  await click('counter');
}

const inputSnapshots = (entries: TimelineEntry[]): string[] =>
  entries.flatMap(({ action }) =>
    action?.params.case === 'input' ? [action.params.value.value] : []
  );

describe('[REQ:BAS-RH-J02] reviewed capture and fresh saved-workflow playback', () => {
  it('keeps edits out of the recording and applies a fresh runtime value exactly once', async () =>
    withJourneyResources(async (resources) => {
      const before = (await fixtureState()).effects.length;
      const recording = await openRecording(resources, `${env.fixture}/`);
      const { path } = recording;
      expect((await rest(RecordingStatusResponseSchema, `${path}/status`)).isRecording).toBe(true);

      // The page sees the entire edit sequence. The journal only needs a parameter.
      await editFixture(path);
      const recorded = await fixtureAfter('effect', before);
      expect(recorded.effects).toHaveLength(before + 1);
      await recording.stop();
      const captured = await rest(GetActionsResponseSchema, `${path}/actions`);
      const { entries, count } = captured;
      expect(count).toBe(entries.length);
      expect(new Set(entries.map(({ id }) => id)).size).toBe(entries.length);
      expect(
        entries.filter(
          ({ action }) =>
            action?.type === ActionType.CLICK &&
            action.params.case === 'click' &&
            action.params.value.selector === '#counter'
        )
      ).toHaveLength(1);
      expect(
        entries.some(
          ({ action }) =>
            action?.params.case === 'navigate' && action.params.value.url === `${env.fixture}/`
        )
      ).toBe(true);
      expect(inputSnapshots(entries).length).toBeGreaterThan(0);
      expect(inputSnapshots(entries).every((value) => value === '')).toBe(true);
      expect(toJsonString(GetActionsResponseSchema, captured).includes(FINAL)).toBe(false);

      // The owner keeps the committed entries after acknowledgement. A second
      // read has no effects and returns no duplicate actions.
      const acknowledged = await rest(GetActionsResponseSchema, `${path}/actions?clear=true`);
      expect(acknowledged.entries.map(({ id }) => id)).toEqual(entries.map(({ id }) => id));
      expect((await rest(GetActionsResponseSchema, `${path}/actions`)).entries).toEqual([]);

      const { project } = await rpc(ProjectsService.method.createProject, {
        name: 'J02',
        folderPath: join(env.projects, randomUUID()),
      });
      const projectId = project?.id ?? '';
      expect(projectId).not.toBe('');
      resources.add('delete project', () =>
        rpc(ProjectsService.method.deleteProject, { id: projectId, deleteFiles: true })
      );

      const generate = `${path}/generate-workflow`;
      const request = create(GenerateWorkflowRequestSchema, {
        name: 'Reviewed recording',
        projectId,
        entries,
      });
      const body = (): JsonValue => toJson(GenerateWorkflowRequestSchema, request);
      const review = await apiRoute<{
        code: string;
        details: { entries: Array<{ id: string; input?: string; replace_url?: boolean }> };
      }>(generate, body(), 422);
      expect(review.code).toBe('recording_review_required');
      const inputs = new Map<string, string>();
      for (const field of review.details.entries) {
        const entry = request.entries.find((candidate) => candidate.id === field.id);
        if (
          !entry?.context?.needsConfirmation ||
          !field.input ||
          field.replace_url ||
          entry.action?.params.case !== 'input' ||
          entry.context.source === RecordingSource.OBSERVATION
        ) {
          throw new Error('Only the synthetic input fields can be acknowledged');
        }
        expect(field.input).toMatch(/^value_[1-9][0-9]*$/);
        inputs.set(field.input, REPLAY);
        entry.context.needsConfirmation = false;
      }
      expect(inputs.size).toBe(inputSnapshots(entries).length);
      const generated = await rest(GenerateWorkflowResponseSchema, generate, body());
      expect(generated.entryCount).toBe(
        entries.filter(({ context }) => context?.source !== RecordingSource.OBSERVATION).length
      );
      resources.add('delete workflow', () =>
        rpc(WorkflowsService.method.deleteWorkflow, { workflowId: generated.workflowId })
      );
      const savedFlow = await rpc(WorkflowsService.method.getWorkflow, {
        workflowId: generated.workflowId,
      });
      const { workflow } = savedFlow;
      const nodes = workflow?.flowDefinition?.nodes ?? [];
      expect(nodes).toHaveLength(generated.nodeCount);
      expect(nodes.filter((node) => node.action?.type === ActionType.NAVIGATE)).toHaveLength(1);
      expect(
        nodes.flatMap(({ action }) =>
          action?.params.case === 'input' ? [action.params.value.value] : []
        )
      ).toEqual(Array.from(inputs.keys(), (name) => `{{${name}}}`));
      expect(
        toJsonString(WorkflowsService.method.getWorkflow.output, savedFlow).includes(FINAL)
      ).toBe(false);

      const savedRun = {
        workflowId: generated.workflowId,
        workflowVersion: workflow?.version,
        waitForCompletion: true,
      };
      // Omitting a runtime value must fail before any browser action.
      await expect(rpc(WorkflowsService.method.executeWorkflow, savedRun)).rejects.toThrow('400');
      expect((await fixtureState()).effects).toHaveLength(before + 1);
      const execution = await rpc(WorkflowsService.method.executeWorkflow, {
        ...savedRun,
        parameters: {
          initialStore: Object.fromEntries(
            Array.from(inputs, ([name, value]) => [
              name,
              { kind: { case: 'stringValue' as const, value } },
            ])
          ),
          artifactConfig: { profile: 'none' },
        },
      });
      expect(execution.status).toBe(ExecutionStatus.COMPLETED);
      const saved = await fixtureAfter('effect', before + 1);
      expect(saved.effects).toHaveLength(before + 2);
      expect(saved.effects.at(-1)?.context).not.toBe(recorded.effects.at(-1)?.context);
      await fieldIs(REPLAY, saved.effects.at(-1)?.context);
      const timeline = await rpc(ExecutionsService.method.getExecutionTimeline, {
        executionId: execution.executionId,
      });
      expect(timeline.entries.map(({ nodeId }) => nodeId)).toEqual(nodes.map(({ id }) => id));
      expect(
        timeline.entries.every(
          ({ aggregates, context }) =>
            aggregates?.status === StepStatus.COMPLETED && context?.success === true
        )
      ).toBe(true);
      expect(
        toJsonString(ExecutionsService.method.getExecutionTimeline.output, timeline).includes(
          REPLAY
        )
      ).toBe(false);
    }));
});
