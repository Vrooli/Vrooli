import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Routes, Route, useLocation } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import * as client from "@/api/client";
import { setLocale } from "@/i18n";
import { renderWithProviders } from "@/test-utils";
import labels from "./i18n/en.json";
import { RunErasure } from "./RunErasure";
import { keys } from "./api";

const id="6c109839-c99b-4e30-9055-499033065985";
const prefix="/api/v1/browser/executions/"+id;
const preview={
  execution_id:id, artifact_files:3, artifact_bytes:2560,
  artifact_sha256:"a".repeat(64), artifact_path_sha256:"b".repeat(64),
  status:"completed",ready:true, external_evidence:0,
};
function fixture() {
  const request=vi.spyOn(client,"request");
  const router:{location?:ReturnType<typeof useLocation>}={};
  function Location(){
    router.location=useLocation();
    return null;
  }
  const {queryClient}=renderWithProviders(
    <MemoryRouter initialEntries={["/review"]} future={{v7_relativeSplatPath:true,v7_startTransition:true}}>
      <Location/>
      <Routes>
        <Route path="/review" element={<RunErasure id={id} title="Fixture" status="completed" back="/runs"/>}/>
        <Route path="/runs" element={<span/>}/>
      </Routes>
    </MemoryRouter>, {withoutRouter:true});
  const user=userEvent.setup();
  const button=(name:string)=>screen.findByRole("button",{name});
  const press=async(name:string)=>user.click(await button(name));
  const confirm=async(text:string)=>fireEvent.change(await screen.findByLabelText(labels.eraseConfirm),{target:{value:text}});
  return {request,router,queryClient,button,press,confirm};
}

describe("local browser erasure",()=>{
  beforeEach(async()=>{await setLocale("en");});
  afterEach(()=>{cleanup();vi.restoreAllMocks();});
  it("previews on demand, sends only the repeated UUID and exact preview, and evicts just this report on verified deletion",async()=>{
    const {request,router,queryClient,button,press,confirm}=fixture();
    queryClient.setQueryDefaults(["workbench"],{gcTime:Infinity});
    const archived=[keys.executions,keys.origins,[...keys.executions,id],[...keys.origins,id],["workbench","timeline",id,2],
      keys.releases,[...keys.releases,"pair"]];
    const other=[...keys.executions,"other"];
    for(const key of [...archived,other]) queryClient.setQueryData(key,"retained");
    request.mockResolvedValueOnce(preview).mockResolvedValueOnce({...preview,deleted:true});
    expect(request).not.toHaveBeenCalled();
    await press(labels.eraseReview);
    expect(request).toHaveBeenCalledWith(prefix+"/purge-preview",{method:"POST",body:"{}"});
    expect(await button(labels.eraseApply)).toBeDisabled();
    await confirm(id.slice(1));
    expect(await button(labels.eraseApply)).toBeDisabled();
    expect(request).toHaveBeenCalledTimes(1);
    await confirm(id);
    await press(labels.eraseApply);
    await waitFor(()=>expect(router.location?.pathname).toBe("/runs"));
    expect(router.location?.state).toEqual({erased:true});
    expect(request).toHaveBeenCalledWith(prefix+"/purge",{method:"POST",body:JSON.stringify({confirmation:id,preview})});
    for(const key of archived) expect(queryClient.getQueryData(key)).toBeUndefined();
    expect(queryClient.getQueryData(other)).toBe("retained");
  });
  it.each([
    [{...preview,ready:false},labels.eraseUnavailable],
    [{...preview,external_evidence:1},labels.eraseExternal],
    [{...preview,execution_id:"other"},labels.eraseUnavailable],
    [{...preview,artifact_bytes:-1},labels.eraseUnavailable],
    [{...preview,status:"failed"},labels.eraseUnavailable],
  ] as const)("does not offer a destructive action for an unauthorized or inconclusive preview %j",async(data,message)=>{
    const {request,press}=fixture();
    request.mockResolvedValueOnce(data);
    await press(labels.eraseReview);
    expect(await screen.findByRole("alert")).toHaveTextContent(message);
    expect(screen.queryByRole("button",{name:labels.eraseApply})).toBeNull();
    await press(labels.cancel);
    expect(request).toHaveBeenCalledTimes(1);
  });
  it("keeps a denied owner preview out of the destructive flow",async()=>{
    const {request,press}=fixture();
    request.mockRejectedValueOnce(new client.DeviceControlApiError("forbidden","sample",403));
    await press(labels.eraseReview);
    expect(await screen.findByRole("alert")).toHaveTextContent(labels.erasePermission);
    expect(screen.queryByRole("button",{name:labels.eraseApply})).toBeNull();
    expect(request).toHaveBeenCalledTimes(1);
  });
  it("requires a fresh review and confirmation after a stale preview or an ambiguous reply",async()=>{
    const {request,press,confirm,button,router}=fixture();
    const retry={...preview,artifact_files:0,artifact_bytes:0};
    request.mockResolvedValueOnce(preview).mockRejectedValueOnce(new client.DeviceControlApiError("changed","sample",412))
      .mockResolvedValueOnce(retry).mockResolvedValueOnce({...retry,artifact_sha256:"c".repeat(64),deleted:true});
    await press(labels.eraseReview);
    await confirm(id);
    await press(labels.eraseApply);
    expect(await screen.findByRole("alert")).toHaveTextContent(labels.eraseChanged);
    await press(labels.eraseRefresh);
    expect(await screen.findByText(labels.eraseRemaining)).toBeVisible();
    expect(await button(labels.eraseApply)).toBeDisabled();
    await confirm(id);
    await press(labels.eraseApply);
    expect(await screen.findByRole("alert")).toHaveTextContent(labels.eraseUnconfirmed);
    expect(router.location?.pathname).toBe("/review");
    expect(request).toHaveBeenCalledTimes(4);
  });
});
