import { render, screen } from "@testing-library/react";
import { useEffect } from "react";
import { MemoryRouter, useLocation, useNavigationType } from "react-router-dom";
import { describe, expect, it } from "vitest";
import { OverlayProvider, useOverlays } from "../state/overlays";
import { useFocusDeepLink } from "./useFocusDeepLink";

/** Mirrors the shell: the page-change reset runs first, then the deep link. */
function Probe() {
  const { focusOpen, reset } = useOverlays();
  const location = useLocation();
  const navigation = useNavigationType();
  useEffect(() => { reset(); }, [reset]);
  useFocusDeepLink();
  return <output data-testid="probe" data-open={String(focusOpen)} data-search={location.search} data-nav={navigation} />;
}

function mount(entry: string) {
  render(<MemoryRouter initialEntries={[entry]}><OverlayProvider><Probe /></OverlayProvider></MemoryRouter>);
  return screen.getByTestId("probe");
}

describe("useFocusDeepLink", () => {
  it("opens the focus scope and drops the parameter with a replace", () => {
    const probe = mount("/?focus=1&view=week");
    expect(probe.dataset.open).toBe("true");
    expect(probe.dataset.search).toBe("?view=week");
    expect(probe.dataset.nav).toBe("REPLACE");
  });

  it("leaves the scope closed and the URL untouched without the parameter", () => {
    const probe = mount("/?view=week");
    expect(probe.dataset.open).toBe("false");
    expect(probe.dataset.search).toBe("?view=week");
    expect(probe.dataset.nav).toBe("POP");
  });

  it("ignores other values of the parameter", () => {
    const probe = mount("/?focus=0");
    expect(probe.dataset.open).toBe("false");
  });
});
