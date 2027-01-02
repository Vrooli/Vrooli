import { renderWithProviders } from "../test-utils";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { LicenseSettings } from "./LicenseSettings";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function display() {
  return renderWithProviders(<LicenseSettings />).queryClient;
}

it("keeps desktop purchase controls out of a local installation", async () => {
  vi.stubGlobal("fetch", vi.fn(() => Promise.resolve(Response.json({enabled: false,batch: true}))));
  const client = display();
  await waitFor(() => expect(client.getQueryState(["desktop-license"])?.status).toBe("success"));
  expect(screen.queryByRole("heading",{name:"Household license"})).toBeNull();
});

it("opens a license on this computer, preserves it on error and accepts a signed refund", async () => {
  const replies = [
    Response.json({enabled:true,batch:false,status:"free"}),
    Response.json({enabled:true,batch:true,status:"active",updates_through:"2027-12-26T00:00:00Z"}),
    Response.json({code:"invalid_request",message:"Could not verify this file."},{status:422}),
    Response.json({enabled:true,batch:false,status:"refunded"}),
  ];
  const request = vi.fn(() => Promise.resolve(replies.shift()));
  vi.stubGlobal("fetch",request);
  const client = display();
  const indicator = await screen.findByRole("status");
  expect(indicator).toHaveTextContent("One photo at a time");
  const button = screen.getByRole("button",{name:"Choose license file"});
  const input = document.querySelector<HTMLInputElement>('input[type="file"]');
  if(!input) throw new Error("File picker missing");
  const open = vi.spyOn(input, "click");
  fireEvent.click(button);
  expect(open).toHaveBeenCalled();
  const choose = (token: string) => {
    const file = new File([token],"image-tools.vrooli-license");
    Object.defineProperty(file,"text",{value:()=>Promise.resolve(token)});
    fireEvent.change(input,{target:{files:[file]}});
  };
  choose("signed-purchase");
  await waitFor(() => expect(indicator).toHaveTextContent("Active on this computer"));
  expect(request).toHaveBeenCalledWith(expect.stringMatching(/\/license$/),expect.objectContaining({method:"POST",body:JSON.stringify({token:"signed-purchase"})}));
  expect(JSON.stringify(client.getQueryData(["desktop-license"]))).not.toContain("signed-purchase");
  expect(client.getMutationCache().getAll()).toHaveLength(0);
  choose("incorrect");
  expect(await screen.findByRole("alert")).toHaveTextContent("Could not verify this file.");
  expect(indicator).toHaveTextContent("Active on this computer");
  choose("signed-refund");
  await waitFor(() => expect(indicator).toHaveTextContent("This purchase was refunded."));
  expect(client.getQueryData(["desktop-license"])).toMatchObject({batch:false});
});

it.each([
  ["newer_release", "This release came out after your year of updates."],
  ["unavailable", "Choose your license file again to restore access."],
])("preserves %s when the chooser is cancelled or a file cannot be opened", async (status, label) => {
  const request = vi.fn(() => Promise.resolve(Response.json({enabled:true,batch:false,status})));
  vi.stubGlobal("fetch",request);
  display();
  const indicator = await screen.findByRole("status");
  expect(indicator).toHaveTextContent(label);
  const input = document.querySelector<HTMLInputElement>('input[type="file"]');
  if (!input) throw new Error("File picker missing");
  fireEvent.change(input,{target:{files:[]}});
  expect(screen.queryByRole("alert")).toBeNull();
  const file = new File(["bad"], "unavailable.vrooli-license");
  Object.defineProperty(file, "text", {value: () => Promise.reject(new Error("unreadable"))});
  fireEvent.change(input,{target:{files:[file]}});
  expect(await screen.findByRole("alert")).toHaveTextContent("Could not open that file.");
  expect(indicator).toHaveTextContent(label);
  expect(request).toHaveBeenCalledTimes(1);
});

it("takes the owner straight to the file chooser from Studio", async () => {
  const old = window.location.href;
  const scroll = Object.getOwnPropertyDescriptor(HTMLElement.prototype, "scrollIntoView");
  const reveal = vi.fn();
  try {
    window.history.replaceState(null, "", "/settings#household");
    HTMLElement.prototype.scrollIntoView = reveal;
    vi.stubGlobal("fetch", vi.fn(() => Promise.resolve(Response.json({enabled:true, batch:false, status:"free"}))));
    display();
    await waitFor(() => expect(reveal).toHaveBeenCalledWith({block:"center"}));
  } finally {
    window.history.replaceState(null, "", old);
    if (scroll) Object.defineProperty(HTMLElement.prototype, "scrollIntoView", scroll);
    else Reflect.deleteProperty(HTMLElement.prototype, "scrollIntoView");
  }
});

it("lets an owner try again or open a file if the shop has stopped selling this version", async () => {
  const request = vi.fn()
    .mockResolvedValueOnce(Response.json({ enabled:true, batch:false, status:"free", shop_origin:"https://shop.test" }))
    .mockResolvedValueOnce(Response.json({ code:"not_found", message:"No public price" }, { status:404 }))
    .mockResolvedValueOnce(Response.json({ price_id:"price_house", amount_cents:1890, currency:"EUR", test:true }));
  vi.stubGlobal("fetch", request);
  display();
  const check = await screen.findByRole("button",{name:"Check price online"});
  expect(request).toHaveBeenCalledTimes(1);
  fireEvent.click(check);
  expect(await screen.findByRole("alert")).toHaveTextContent("The shop has no matching household offer right now.");
  expect(screen.queryByRole("link",{name:"Review purchase"})).toBeNull();
  expect(screen.getByRole("button",{name:"Choose license file"})).toBeEnabled();
  expect(request).toHaveBeenCalledTimes(2);
  fireEvent.click(check);
  expect(await screen.findByRole("link",{name:"Review purchase"})).toHaveAttribute("href", "https://shop.test/checkout?price_id=price_house&household_app=image-tools&feature=batch");
  expect(screen.getByRole("status")).toHaveTextContent("Test checkout only");
  expect(screen.queryByRole("alert")).toBeNull();
});

it("keeps the shop and file chooser out of another user’s Settings", async () => {
  const old = window.location.href;
  window.history.replaceState(null, "", "/settings#household");
  try {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json({ code:"forbidden", message:"Owner only" }, { status:403 })));
    display();
    expect(await screen.findByRole("alert")).toHaveTextContent("Only the desktop owner can manage this license.");
    expect(screen.queryByRole("link")).toBeNull();
    expect(screen.queryByRole("button")).toBeNull();
  } finally {
    window.history.replaceState(null, "", old);
  }
});
