import { afterEach, expect, it, vi } from "vitest";
import { act, fireEvent, renderHook, screen } from "@testing-library/react";
import { renderWithProviders as render } from "../test-utils";
import { HomeScreenGuide, phonePlatform } from "@vrooli/react-component-library/HomeScreenGuide/1";
import { usePhoneInstall } from "../components/usePhoneInstall";
import { phoneLink } from "../components/settings/PhoneSection";
import { policyFor } from "../lib/distribution";

afterEach(() => { vi.unstubAllGlobals(); localStorage.removeItem("web-console.hide-install-guide"); });
it("matches the phone and lets a desktop user switch browsers", () => {
  expect(phonePlatform("Macintosh", 5)).toBe("ios");
  expect(phonePlatform("Macintosh", 0)).toBeUndefined();
  expect(phonePlatform("Linux Android")).toBe("android");
  render(<HomeScreenGuide initialPlatform="ios" />);
  const next = () => fireEvent.click(screen.getByRole("button", {name:"Next"}));
  expect(screen.getByText("Share from Safari")).toBeVisible();
  next();
  next();
  expect(screen.getByText(/Turn on Open as Web App/)).toBeVisible();
  fireEvent.click(screen.getByRole("tab", {name:"Android"}));
  expect(screen.getByText("1 of 3")).toBeVisible();
  const slide = screen.getByTestId("home-screen-guide-swipe-region");
  const track = screen.getByTestId("home-screen-guide-carousel-track");
  expect(screen.queryByTestId("home-screen-guide-swipe-hint")).toBeNull();
  fireEvent.pointerDown(slide,{pointerId:1,pointerType:"touch",clientX:200,clientY:70,button:0});
  fireEvent.pointerMove(slide,{pointerId:1,pointerType:"touch",clientX:120,clientY:72});
  expect(track).toHaveAttribute("data-drag-x", "-80");
  expect(track).toHaveAttribute("style", expect.stringContaining("-80px"));
  fireEvent.pointerUp(slide,{pointerId:1,pointerType:"touch",clientX:45,clientY:72});
  expect(screen.getByText("2 of 3")).toBeVisible();
  next();
  expect(screen.getByText(/Tap Install to confirm/)).toBeVisible();
  fireEvent.click(screen.getByRole("button",{name:"Replay"}));
  expect(screen.getByText("1 of 3")).toBeVisible();
});
it("suppresses the invitation after dismissal and in installed mode", () => {
  vi.stubGlobal("location", {protocol:"https:"});
  vi.stubGlobal("navigator", {userAgent:"iPhone"});
  const a = renderHook(usePhoneInstall);
  const banner = a.result.current.banner;
  if (!banner) throw Error("missing invitation");
  act(() => banner.onDismiss?.());
  expect(renderHook(usePhoneInstall).result.current.banner).toBeFalsy();
  localStorage.removeItem("web-console.hide-install-guide");
  vi.stubGlobal("navigator", {userAgent:"iPhone", standalone:true});
  expect(renderHook(usePhoneInstall).result.current.banner).toBeFalsy();
});
it("only shows safe handoff URLs", () => {
  expect(phoneLink("https://console.example.com")).toBe("https://console.example.com/");
  for (const bad of ["javascript:alert(1)", "http://example.com","https://user@host","https://host/?token=x"]) expect(phoneLink(bad)).toBeUndefined();
  expect(phoneLink("https://example.com",true)).toBeUndefined();
});
it("keeps store and unrecognized builds out of web checkout and phone management", () => {
  for (const ch of ["apple-store","microsoft-store","google-play","unknown"]) {
    expect(policyFor(ch).phoneAccess).toBe(false);
    expect(policyFor(ch).billing).not.toBe("web");
  }
  expect(policyFor("direct").phoneAccess).toBe(true);
  expect(policyFor("sideload").installPrompt).toBe(false);
});

it("hands off a clean HTTPS address without the session path or token", async () => {
  const { QueryClientProvider, QueryClient } = await import("@tanstack/react-query");
  const { default: PhoneSection } = await import("../components/settings/PhoneSection");
  vi.stubGlobal("location", { origin: "https://console.example", protocol: "https:", href:"https://console.example/session?token=secret" });
  const writeText = vi.fn().mockResolvedValue(undefined);
  vi.stubGlobal("navigator", { userAgent:"Desktop", clipboard:{ writeText } });
  render(<QueryClientProvider client={new QueryClient()}><PhoneSection open /></QueryClientProvider>);
  fireEvent.click(screen.getByRole("button",{name:"Copy address"}));
  expect(writeText).toHaveBeenCalledWith("https://console.example/");
  expect(await screen.findByText("Address copied")).toBeVisible();
  expect(screen.queryByText(/secret/)).toBeNull();
});

it("saves the domain before offering access and never requests an automatic grant", async () => {
  const { QueryClientProvider, QueryClient } = await import("@tanstack/react-query");
  const { default: PhoneSection } = await import("../components/settings/PhoneSection");
  const api = await import("../api/client");
  const endpoint = vi.spyOn(api, "authenticatedRestFetch");
  const changes: unknown[] = [];
  endpoint.mockImplementation(async (_, init) => {
    if (typeof init?.body === "string") changes.push(JSON.parse(init.body));
    return Response.json({protected:false, exposed:false, canRegister:changes.length===0,
      address:changes.length ? "https://web-console.example.com" : undefined,
      managerUrl:"http://localhost:21240"});
  });
  vi.stubGlobal("location", {origin:"http://localhost:21233",protocol:"http:"});
  const client = new QueryClient();
  try {
    render(<QueryClientProvider client={client}><PhoneSection open /></QueryClientProvider>);
    fireEvent.change(await screen.findByLabelText("Your Cloudflare domain"),{target:{value:"example.com"}});
    fireEvent.click(screen.getByRole("button",{name:"Save address"}));
    expect(await screen.findByText("https://web-console.example.com")).toBeVisible();
    expect(screen.getByRole("link",{name:"Set up Web Console in Tunnel Manager"})).toHaveAttribute("href","http://localhost:21240/settings?phone=web-console");
    expect(changes).toEqual([{action:"register",domain:"example.com"}]);
    expect(screen.queryByText("Allow access for one hour")).toBeNull();
  } finally {endpoint.mockRestore();client.clear();}
});
