import { createClient } from "@connectrpc/connect";
import { SupplementService, type Intake, type RecordIntakeRequest } from "@vrooli/proto-types/nutrition-planner/v1/supplement/supplement_pb";
import { transport } from "./client";

const client = createClient(SupplementService, transport);

export type SupplementSchedule = { id: string; revision: bigint; productRevisionId: string; dose: string; doseUnit: string; weekdays: number[]; startDate: string; endDate: string; paused: boolean; confirmed: boolean; createdAt: string; localTimes: string[] };
export type SupplementIntake = Intake;

function mapSchedule(schedule: SupplementSchedule): SupplementSchedule { return { ...schedule, weekdays: [...schedule.weekdays], localTimes: [...schedule.localTimes] }; }

export function scheduleAppliesOnLocalDate(schedule: SupplementSchedule, localDate: string): boolean {
  if (!schedule.confirmed || schedule.paused || localDate < schedule.startDate || (schedule.endDate !== "" && localDate > schedule.endDate)) return false;
  const date = new Date(`${localDate}T00:00:00Z`);
  return !Number.isNaN(date.getTime()) && schedule.weekdays.includes(date.getUTCDay());
}

export async function listSupplementSchedules(workspaceId: string): Promise<SupplementSchedule[]> {
  const response = await client.listSchedules({ workspaceId });
  return response.schedules.map((schedule) => mapSchedule(schedule));
}

export async function createSupplementSchedule(input: { workspaceId: string; productRevisionId: string; dose: string; doseUnit: string; weekdays: number[]; startDate: string; endDate?: string; confirmed: boolean; localTimes?: string[] }): Promise<SupplementSchedule> {
  const response = await client.createSchedule({ ...input, endDate: input.endDate ?? "" });
  if (!response.schedule) throw new Error("The API returned no supplement schedule.");
  return mapSchedule(response.schedule);
}

export async function updateSupplementSchedule(input: { workspaceId: string; id: string; expectedRevision: bigint; productRevisionId?: string; dose: string; doseUnit: string; weekdays: number[]; startDate: string; endDate?: string; paused: boolean; confirmed: boolean; localTimes?: string[] }): Promise<SupplementSchedule> {
  const { localTimes, ...draft } = input;
  const response = await client.updateSchedule({ ...draft, endDate: draft.endDate ?? "", times: localTimes === undefined ? undefined : { localTimes } });
  if (!response.schedule) throw new Error("The API returned no updated supplement schedule.");
  return mapSchedule(response.schedule);
}

export async function listSupplementIntakes(workspaceId: string): Promise<SupplementIntake[]> {
  return (await client.listIntakes({ workspaceId })).intakes;
}

export async function recordSupplementIntake(input: Omit<RecordIntakeRequest, "$typeName" | "$unknown">): Promise<SupplementIntake> {
  const response = await client.recordIntake(input);
  if (!response.intake) throw new Error("The API returned no supplement intake.");
  return response.intake;
}
