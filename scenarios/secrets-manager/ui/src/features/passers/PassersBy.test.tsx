import {usePassers} from "./usePassers";
import {renderWithProviders} from "../../test-utils";
import { act, cleanup, fireEvent, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { PassersBy } from "./PassersBy";
import type { PassersState } from "./usePassers";

function state(overrides: Partial<PassersState> = {}): PassersState {
  return { enabled: true, setEnabled: vi.fn(), seen: [], markSeen: vi.fn(), reducedMotion: false, ...overrides };
}

function passTime(ms: number) { act(() => { vi.advanceTimersByTime(ms); }); }

beforeEach(() => { vi.useFakeTimers(); vi.setSystemTime(0); });
afterEach(() => { cleanup(); vi.useRealTimers(); });

describe("passers-by in the sky", () => {
  // [REQ:SEC-PASSER-001]
  it("appear about once a minute, one at a time", () => {
    renderWithProviders(<PassersBy passers={state()} />);
    expect(screen.queryByTestId("passer-by")).not.toBeInTheDocument();
    passTime(61_000);
    expect(screen.getByTestId("passer-by")).toBeInTheDocument();
  });

  // [REQ:SEC-PASSER-001]
  it("say what they are when pressed, and are remembered", () => {
    const passers = state();
    renderWithProviders(<PassersBy passers={passers} />);
    passTime(61_000);
    fireEvent.click(screen.getByTestId("passer-by"));
    expect(screen.getByTestId("passer-says").textContent ?? "").not.toBe("");
    expect(passers.markSeen).toHaveBeenCalled();
    fireEvent.click(screen.getByText(/fine/));
    expect(screen.queryByTestId("passer-says")).toBeNull();
  });

  // [REQ:SEC-PASSER-001]
  it("do not appear when turned off", () => {
    renderWithProviders(<PassersBy passers={state({ enabled: false })} />);
    passTime(180_000);
    expect(screen.queryByTestId("passer-by")).not.toBeInTheDocument();
  });

  // [REQ:SEC-PASSER-001]
  it("do not appear with less movement set", () => {
    renderWithProviders(<PassersBy passers={state({ reducedMotion: true })} />);
    passTime(180_000);
    expect(screen.queryByTestId("passer-by")).not.toBeInTheDocument();
  });
});

// [REQ:SEC-PASSER-001]
it("persists only encounters, ignores malformed preferences, and responds to less movement",()=>{
 const original=window.matchMedia;
 const listener=vi.fn();const motionQuery={matches:false,addEventListener:listener,removeEventListener:vi.fn()};
 Object.defineProperty(window,"matchMedia",{configurable:true,value:()=>motionQuery});
 localStorage.setItem("secrets-manager.passers.seen","{");
 function Sky(){
   const state=usePassers();
   return <PassersBy passers={state}/>;
 }
 try{
  renderWithProviders(<Sky/>);
  passTime(61000);
  fireEvent.click(screen.getByTestId("passer-by"));
  const saved=JSON.parse(localStorage.getItem("secrets-manager.passers.seen")||"[]") as string[];
  expect(saved).toHaveLength(1);
  const motion=listener.mock.calls[0]?.[1] as (value:{matches:boolean})=>void;
  motionQuery.matches=true;act(()=>motion({matches:true}));
  expect(screen.queryByTestId("passer-by")).toBeNull();
 }finally{
  localStorage.clear();Object.defineProperty(window,"matchMedia",{configurable:true,value:original});
 }
});
