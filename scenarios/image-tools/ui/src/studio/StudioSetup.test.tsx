import { create } from "@bufbuild/protobuf";
import { ListOperationModelsResponseSchema, GetModelStorageResponseSchema, InstallModelResponseSchema, ProvisionModelsResponseSchema } from "@vrooli/proto-types/image-tools/v1/models/models_pb";
import { ListJobsResponseSchema } from "@vrooli/proto-types/image-tools/v1/jobs/jobs_pb";
import { expect, it, vi } from "vitest";
import { screen, waitFor } from "@testing-library/react";
import { stepsApi } from "../api/steps";
import { jobsClient, JobState } from "../api/jobs";
import { setupStudio, show, press, button, inSheet, sheet } from "../test-utils/studio";
import * as models from "../api/models";
import * as evidence from "../api/evidence";

const db=setupStudio();

function setup(stateNeeded="needs_model_install") {
  let ready=false;
  const id="sharp";
  vi.mocked(evidence.getEvidence).mockResolvedValue({model_id:id,reason:"",estimated_seconds:7,picks:0,wins:0,model_bytes:80000000});
  vi.spyOn(models,"listOperationModels").mockImplementation(()=>Promise.resolve(create(ListOperationModelsResponseSchema,{
    candidates:[{model:{id,name:"Sharp",operations:["deblur"],enabled:true},readyState:ready?"ready":stateNeeded}],
  })));
  vi.spyOn(models.modelsClient,"getModelStorage").mockResolvedValue(create(GetModelStorageResponseSchema,{report:{headroomBytes:900000000n}}));
  const install=vi.spyOn(models.modelsClient,"installModel").mockResolvedValue(create(InstallModelResponseSchema,{jobId:"task"}));
  const jobs=vi.spyOn(jobsClient,"listJobs");
  const activity=(state?:JobState)=>{
    ready=state===JobState.SUCCEEDED;
    jobs.mockResolvedValue(create(ListJobsResponseSchema,{jobs:state?[{id:"task",state,operation:stateNeeded==="needs_backend"?"model_provision":"model_install",request:{modelId:id},progress:42}]:[]}));
  };
  activity();
  return {activity,install};
}

it("reviews the download on the photo and unlocks deblur only after readiness refreshes",async()=>{
  const {activity,install}=setup();
  show("/studio/hill?tool=deblur",true);
  await waitFor(()=>expect(button("Download")).toBeEnabled());
  await press("Download");
  expect(sheet().getByText(/^Model files$/)).toBeVisible();
  expect(install).not.toHaveBeenCalled();
  await waitFor(()=>expect(sheet().getByRole("button",{name:"Download"})).toBeEnabled());
  activity(JobState.SUCCEEDED);
  inSheet("Download");
  await waitFor(()=>expect(install).toHaveBeenCalledWith({id:"sharp"}));
  await waitFor(()=>expect(button("Sharpen a blurry photo")).toBeEnabled());
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(stepsApi.render).not.toHaveBeenCalled();
  await press("Sharpen a blurry photo");
  await waitFor(()=>expect(stepsApi.render).toHaveBeenCalledOnce());
  expect(db.picture.steps).toHaveLength(1);
  expect(db.picture.steps[0]).toMatchObject({model:"sharp",tool:"deblur"});
});

it("reattaches to active setup on entry without repeating the download",async()=>{
  const {activity,install}=setup();
  activity(JobState.RUNNING);
  show("/studio/hill?tool=deblur");
  expect(await screen.findByRole("progressbar")).toHaveAttribute("value","42");
  expect(screen.queryByRole("button",{name:"Download"})).toBeNull();
  expect(install).not.toHaveBeenCalled();
  expect(stepsApi.render).not.toHaveBeenCalled();
});

it("keeps failed setup on the same step for review and explicit retry",async()=>{
  const {activity,install}=setup();
  show("/studio/hill?tool=deblur");
  await waitFor(()=>expect(button("Download")).toBeEnabled());
  await press("Download");
  await waitFor(()=>expect(sheet().getByRole("button",{name:"Download"})).toBeEnabled());
  activity(JobState.FAILED);
  inSheet("Download");
  await screen.findByRole("button",{name:"Review setup"});
  await press("Review setup");
  await waitFor(()=>expect(button("Download")).toBeEnabled());
  expect(install).toHaveBeenCalledOnce();
  expect(stepsApi.render).not.toHaveBeenCalled();
});

it("prepares only the selected backend when the model is already present",async()=>{
  const {activity,install}=setup("needs_backend");
  const prepare=vi.spyOn(models.modelsClient,"provisionModels").mockResolvedValue(create(ProvisionModelsResponseSchema,{jobId:"task"}));
  show("/studio/hill?tool=deblur");
  await waitFor(()=>expect(button("Set up")).toBeEnabled());
  await press("Set up");
  await waitFor(()=>expect(sheet().getByRole("button",{name:"Set up"})).toBeEnabled());
  activity(JobState.SUCCEEDED);
  inSheet("Set up");
  await waitFor(()=>expect(button("Sharpen a blurry photo")).toBeEnabled());
  expect(prepare).toHaveBeenCalledWith({modelIds:["sharp"]});
  expect(install).not.toHaveBeenCalled();
  expect(stepsApi.render).not.toHaveBeenCalled();
});
