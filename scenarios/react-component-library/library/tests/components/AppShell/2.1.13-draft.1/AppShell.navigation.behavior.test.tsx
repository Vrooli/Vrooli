import {
  cleanup,
  fireEvent,
  render,
  screen,
  within,
} from "@testing-library/react";
import {
  MemoryRouter,
  Outlet,
  Route,
  Routes,
  useLocation,
} from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  AppShell,
  RouterAppShell,
  type AppShellNavItem,
} from "@vrooli/react-component-library/AppShell/2";

const items = [
  { id: "home", label: "Home", href: "/", icon: null },
  {
    id: "disabled",
    label: "Disabled",
    href: "/disabled",
    icon: null,
    disabled: true,
  },
];

function RouterShell({
  onRouteActivation,
}: {
  onRouteActivation?: (item: AppShellNavItem) => void;
}) {
  const { pathname } = useLocation();
  const links = [
    { id: "home", label: "Home", href: "/", icon: null, testId: "home-link" },
    {
      id: "settings",
      label: "Settings",
      href: "/settings",
      icon: null,
      testId: "settings-link",
    },
    {
      id: "disabled",
      label: "Disabled",
      href: "/disabled",
      icon: null,
      disabled: true,
      testId: "disabled-link",
    },
  ];
  return (
    <RouterAppShell
      brand="Example"
      mobileNav="menu-tabs"
      onRouteActivation={onRouteActivation}
      items={links.map((item) => ({
        ...item,
        current: item.href === pathname,
      }))}
    >
      <Outlet />
    </RouterAppShell>
  );
}

afterEach(cleanup);

function dispatchNativeClickWithoutJSDOMNavigation(
  anchor: HTMLElement,
  init: MouseEventInit = {},
): boolean {
  let remainedUnprevented = false;
  const stopJSDOMNavigation = (event: MouseEvent) => {
    if (event.target !== anchor) return;
    remainedUnprevented = !event.defaultPrevented;
    event.preventDefault();
  };
  document.addEventListener("click", stopJSDOMNavigation);
  anchor.dispatchEvent(
    new MouseEvent("click", {
      bubbles: true,
      cancelable: true,
      button: 0,
      ...init,
    }),
  );
  document.removeEventListener("click", stopJSDOMNavigation);
  return remainedUnprevented;
}

describe("AppShell draft link activation", () => {
  it("keeps router-native desktop and tab hrefs under an absolute basename", () => {
    render(
      <MemoryRouter basename="/proxy/tools" initialEntries={["/proxy/tools/"]}>
        <RouterAppShell
          brand="Example"
          resolveTo={(item) =>
            item.href === "/settings" ? `${item.href}?mode=preview` : item.href
          }
          items={[
            {
              id: "home",
              label: "Home",
              href: "/",
              icon: null,
              testId: "home",
            },
            {
              id: "settings",
              label: "Settings",
              href: "/settings",
              icon: null,
            },
          ]}
        >
          <p>Content</p>
        </RouterAppShell>
      </MemoryRouter>,
    );

    const settings = screen.getByRole("link", { name: "Settings" });
    expect(settings).toHaveAttribute(
      "href",
      "/proxy/tools/settings?mode=preview",
    );
    expect(screen.getByTestId("home-tab")).toHaveAttribute(
      "href",
      "/proxy/tools",
    );
    expect(screen.getByRole("link", { name: "Home" })).toHaveAttribute(
      "href",
      "/proxy/tools",
    );
  });

  it("owns one labelled primary navigation and a skip link to its main region", () => {
    render(
      <AppShell brand="Example" items={items}>
        <p>Content</p>
      </AppShell>,
    );

    expect(
      screen.getAllByRole("navigation", { name: "Primary navigation" }),
    ).toHaveLength(1);
    expect(screen.getByTestId("app-shell-tabs")).toHaveAttribute(
      "aria-label",
      "Mobile navigation",
    );
    expect(screen.getAllByRole("main")).toHaveLength(1);
    expect(screen.getByTestId("app-shell-skip")).toHaveAttribute(
      "href",
      "#app-shell-main",
    );
    expect(screen.getByTestId("app-shell-main")).toHaveAttribute(
      "id",
      "app-shell-main",
    );
  });

  it("routes through the public router adapter and preserves current and disabled states", async () => {
    render(
      <MemoryRouter initialEntries={["/settings"]}>
        <Routes>
          <Route element={<RouterShell />}>
            <Route index element={<p>Home page</p>} />
            <Route path="settings" element={<p>Settings page</p>} />
          </Route>
        </Routes>
      </MemoryRouter>,
    );

    const home = screen.getByTestId("home-link");
    const settings = screen.getByTestId("settings-link");
    const homeTab = screen.getByTestId("home-link-tab");
    const settingsTab = screen.getByTestId("settings-link-tab");
    const disabled = screen.getByTestId("disabled-link");
    expect(settings).toHaveAttribute("aria-current", "page");
    expect(settingsTab).toHaveAttribute("aria-current", "page");
    expect(disabled).toHaveAttribute("aria-disabled", "true");
    expect(disabled).not.toHaveAttribute("href");
    const disabledTab = screen.getByTestId("disabled-link-tab");
    expect(disabledTab).toHaveAttribute("aria-disabled", "true");
    expect(disabledTab).not.toHaveAttribute("href");
    const disabledActivation = new MouseEvent("click", {
      bubbles: true,
      cancelable: true,
      button: 0,
    });
    disabled.dispatchEvent(disabledActivation);
    expect(disabledActivation.defaultPrevented).toBe(true);
    expect(screen.getByText("Settings page")).toBeInTheDocument();
    fireEvent.click(home);
    await screen.findByText("Home page");
    expect(home).toHaveAttribute("aria-current", "page");
    expect(homeTab).toHaveAttribute("aria-current", "page");
    expect(settings).not.toHaveAttribute("aria-current");
    expect(settingsTab).not.toHaveAttribute("aria-current");

    fireEvent.click(screen.getByTestId("app-shell-menu"));
    const menuPanel = screen.getByTestId("app-shell-menu-panel");
    const menuHome = within(menuPanel).getByTestId("home-link");
    fireEvent.click(menuHome);
    await screen.findByText("Home page");
    expect(home).toHaveAttribute("aria-current", "page");
    expect(
      screen.queryByTestId("app-shell-menu-panel"),
    ).not.toBeInTheDocument();
  });

  it("notifies scenario observers for plain internal activation only", async () => {
    const onRouteActivation = vi.fn();
    render(
      <MemoryRouter initialEntries={["/"]}>
        <Routes>
          <Route
            element={<RouterShell onRouteActivation={onRouteActivation} />}
          >
            <Route index element={<p>Home page</p>} />
            <Route path="settings" element={<p>Settings page</p>} />
          </Route>
        </Routes>
      </MemoryRouter>,
    );

    const settings = screen.getByTestId("settings-link");
    expect(
      dispatchNativeClickWithoutJSDOMNavigation(settings, { ctrlKey: true }),
    ).toBe(true);
    expect(onRouteActivation).not.toHaveBeenCalled();

    fireEvent.click(settings);
    await screen.findByText("Settings page");
    expect(onRouteActivation).toHaveBeenCalledOnce();
    expect(onRouteActivation).toHaveBeenCalledWith(
      expect.objectContaining({ id: "settings", href: "/settings" }),
    );
  });

  it("routes plain primary clicks and leaves modified or non-primary clicks native", () => {
    const navigate = vi.fn();
    render(
      <AppShell brand="Example" items={items} onNavigate={navigate}>
        <p>Content</p>
      </AppShell>,
    );
    const link = screen.getByRole("link", { name: "Home" });

    const plain = new MouseEvent("click", {
      bubbles: true,
      cancelable: true,
      button: 0,
    });
    link.dispatchEvent(plain);
    expect(plain.defaultPrevented).toBe(true);
    expect(navigate).toHaveBeenCalledOnce();
    expect(navigate).toHaveBeenLastCalledWith(items[0]);

    for (const init of [
      { button: 0, ctrlKey: true },
      { button: 0, metaKey: true },
      { button: 0, shiftKey: true },
      { button: 0, altKey: true },
      { button: 1 },
    ]) {
      const event = new MouseEvent("click", {
        bubbles: true,
        cancelable: true,
        ...init,
      });
      link.dispatchEvent(event);
      expect(event.defaultPrevented).toBe(false);
    }
    expect(navigate).toHaveBeenCalledOnce();
  });

  it.each([
    ["new-window target", { target: "_blank" }],
    ["download", { download: true }],
  ])("preserves native %s behavior", (_behavior, attributes) => {
    const navigate = vi.fn();
    render(
      <AppShell
        brand="Example"
        items={items}
        onNavigate={navigate}
        renderLink={(_item, props) => <a {...props} {...attributes} />}
      >
        <p>Content</p>
      </AppShell>,
    );
    const link = screen.getByRole("link", { name: "Home" });
    const click = new MouseEvent("click", {
      bubbles: true,
      cancelable: true,
      button: 0,
    });

    link.dispatchEvent(click);

    expect(click.defaultPrevented).toBe(false);
    expect(navigate).not.toHaveBeenCalled();
  });

  it.each([
    ["external URL", "https://outside.example/help"],
    ["fragment", "#details"],
    ["empty fragment", "#"],
    ["mailto URL", "mailto:help@example.com"],
  ])("leaves %s navigation to the browser", (_kind, href) => {
    const nativeItems = [{ ...items[0], href }];
    render(
      <MemoryRouter>
        <RouterAppShell brand="Example" items={nativeItems}>
          <p>Content</p>
        </RouterAppShell>
      </MemoryRouter>,
    );
    const link = screen.getByRole("link", { name: "Home" });
    expect(dispatchNativeClickWithoutJSDOMNavigation(link)).toBe(true);
  });

  it("applies the same native-link contract to mobile tabs", () => {
    const navigate = vi.fn();
    const mobileItems = items.map((item) => ({
      ...item,
      testId: `${item.id}-link`,
    }));
    render(
      <AppShell brand="Example" items={mobileItems} onNavigate={navigate}>
        <p>Content</p>
      </AppShell>,
    );
    const link = screen.getByTestId("home-link-tab");

    const plain = new MouseEvent("click", {
      bubbles: true,
      cancelable: true,
      button: 0,
    });
    link.dispatchEvent(plain);
    expect(plain.defaultPrevented).toBe(true);
    expect(navigate).toHaveBeenCalledOnce();

    for (const init of [
      { button: 0, ctrlKey: true },
      { button: 0, metaKey: true },
      { button: 0, shiftKey: true },
      { button: 0, altKey: true },
      { button: 1 },
    ]) {
      const event = new MouseEvent("click", {
        bubbles: true,
        cancelable: true,
        ...init,
      });
      link.dispatchEvent(event);
      expect(event.defaultPrevented).toBe(false);
    }
    expect(navigate).toHaveBeenCalledOnce();

    const disabled = screen.getByTestId("disabled-link-tab");
    expect(disabled).toHaveAttribute("aria-disabled", "true");
    expect(disabled).not.toHaveAttribute("href");
    const disabledActivation = new MouseEvent("click", {
      bubbles: true,
      cancelable: true,
      button: 0,
    });
    disabled.dispatchEvent(disabledActivation);
    expect(disabledActivation.defaultPrevented).toBe(true);
    expect(navigate).toHaveBeenCalledOnce();
  });

  it("does not route disabled or already-prevented activations", () => {
    const navigate = vi.fn();
    render(
      <AppShell brand="Example" items={items} onNavigate={navigate}>
        <p>Content</p>
      </AppShell>,
    );
    const disabled = screen.getByRole("link", { name: "Disabled" });
    expect(disabled).toHaveAttribute("aria-disabled", "true");
    expect(disabled).not.toHaveAttribute("href");
    const disabledClick = new MouseEvent("click", {
      bubbles: true,
      cancelable: true,
      button: 0,
    });
    disabled.dispatchEvent(disabledClick);
    expect(disabledClick.defaultPrevented).toBe(true);

    const link = screen.getByRole("link", { name: "Home" });
    const handled = new MouseEvent("click", {
      bubbles: true,
      cancelable: true,
      button: 0,
    });
    handled.preventDefault();
    link.dispatchEvent(handled);
    expect(navigate).not.toHaveBeenCalled();
  });

  it("keeps custom renderLink and native routing when no onNavigate is supplied", () => {
    const renderLink = vi.fn((_item, props) => (
      <a {...props}>{props.children}</a>
    ));
    render(
      <AppShell brand="Example" items={items} renderLink={renderLink}>
        <p>Content</p>
      </AppShell>,
    );
    const link = screen.getByRole("link", { name: "Home" });
    const click = new MouseEvent("click", {
      bubbles: true,
      cancelable: true,
      button: 0,
    });
    link.dispatchEvent(click);
    expect(click.defaultPrevented).toBe(false);
    expect(renderLink).toHaveBeenCalled();
  });
});
