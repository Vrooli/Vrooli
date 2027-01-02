import { randomUUID } from 'node:crypto';
import { fromJson, type JsonValue } from '@bufbuild/protobuf';
import { ActionType } from '@vrooli/proto-types/browser-automation-studio/v1/actions/action_pb';
import {
  CreateRecordingSessionResponseSchema,
  StartRecordingResponseSchema,
  StopRecordingResponseSchema,
} from '@vrooli/proto-types/browser-automation-studio/v1/recording/session_pb';
import { TimelineEntrySchema } from '@vrooli/proto-types/browser-automation-studio/v1/timeline/entry_pb';
import { SessionProfilesService } from '@vrooli/proto-types/browser-automation-studio/v1/session_profiles/session_profiles_pb';
import { VIEWPORT, apiRoute, rest, rpc, target, type JourneyResourceScope } from './support';

export async function openRecording(
  resources: JourneyResourceScope,
  url: string
): Promise<{ path: string; click(): Promise<number>; stop(): Promise<void> }> {
  // Separate profiles prevent intentional profile continuation from
  // attaching a previously closed test's actions to this recording.
  const { profile } = await rpc(SessionProfilesService.method.create, { name: randomUUID() });
  if (!profile?.id) throw new Error('Missing synthetic profile');
  resources.add('delete recording profile', () =>
    rpc(SessionProfilesService.method.delete, { id: profile.id })
  );
  const { sessionId } = await rest(
    CreateRecordingSessionResponseSchema,
    '/recordings/live/session',
    {
      session_profile_id: profile.id,
      viewport_width: VIEWPORT.width,
      viewport_height: VIEWPORT.height,
      initial_url: url,
      restore_tabs: false,
    }
  );
  const path = `/recordings/live/${sessionId}`;
  resources.add('close recording session', () =>
    apiRoute(`/recordings/live/session/${sessionId}/close`, {})
  );
  await rest(StartRecordingResponseSchema, '/recordings/live/start', {
    session_id: sessionId,
    frame_fps: 1,
  });
  return {
    path,
    async click(): Promise<number> {
      const id = randomUUID();
      const receipt = await apiRoute<{ input_id: string; applied_sequence: number }>(
        `${path}/input`,
        {
          type: 'pointer',
          action: 'click',
          input_id: id,
          button: 'left',
          ...target('counter'),
        }
      );
      if (receipt.input_id !== id || !Number.isSafeInteger(receipt.applied_sequence)) {
        throw new Error('Input was not acknowledged by its owner');
      }
      return receipt.applied_sequence;
    },
    async stop(): Promise<void> {
      const response = await rest(StopRecordingResponseSchema, `${path}/stop`, {});
      expect(response.recordingId).not.toBe('');
    },
  };
}

type TimelinePage = {
  entries: { entry?: JsonValue; pageId: string }[];
  hasMore: boolean;
  totalEntries: number;
};

/** Read the next durable pages without replaying any earlier action. */
export class ClickJournal {
  private readonly clicks: { id: string; pageId: string; sequence: number; selector: string }[] =
    [];
  private offset = 0;
  constructor(
    private readonly path: string,
    private readonly limit = 1000
  ) {}

  async read(): Promise<typeof this.clicks> {
    for (;;) {
      const page = await apiRoute<TimelinePage>(
        `${this.path}/timeline?limit=${this.limit}&offset=${this.offset}`
      );
      for (const item of page.entries) {
        if (!item.entry) continue;
        const row = fromJson(TimelineEntrySchema, item.entry);
        if (row.action?.type === ActionType.CLICK && row.action.params.case === 'click') {
          this.clicks.push({
            id: row.id,
            pageId: item.pageId,
            sequence: row.sequenceNum,
            selector: row.action.params.value.selector,
          });
        }
      }
      this.offset += page.entries.length;
      if (!page.hasMore) {
        if (this.offset !== page.totalEntries) throw new Error('Incomplete journal page');
        return this.clicks;
      }
      if (!page.entries.length || this.offset >= page.totalEntries)
        throw new Error('Inconsistent journal cursor');
    }
  }
}
