import { createRouterTransport } from "@connectrpc/connect";
import { AppState, LibraryService } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { LOCAL, WrongComputerError } from "./answer";
import { createApi } from "./library";

describe("opening a shared workspace", () => {
  it("requests the selected other computer with sharedDataset true, and leaves ordinary opens unchanged", async () => {
    const calls: { target: string; appId: string; sharedDataset: boolean }[] = [];
    const transport = createRouterTransport((router) => router.service(LibraryService, {
      openApp(request) {
        calls.push({ target: request.target, appId: request.appId, sharedDataset: request.sharedDataset });
        return { computer: { target: request.target, id: request.target }, state: AppState.ON, url: `https://${request.appId}.shared.example.test/` };
      },
    }));
    const api = createApi(transport, "mini");

    const shared = await api.openShared("aquila");
    expect(shared.url).toBe("https://aquila.shared.example.test/");
    expect(calls).toEqual([{ target: "mini", appId: "aquila", sharedDataset: true }]);

    await api.open("aquila");
    expect(calls.at(-1)).toEqual({ target: "mini", appId: "aquila", sharedDataset: false });
  });

  it("never asks this computer for a shared workspace", async () => {
    let called = false;
    const transport = createRouterTransport((router) => router.service(LibraryService, {
      openApp() {
        called = true;
        return { computer: { target: LOCAL, id: "home" }, state: AppState.ON, url: "https://aquila.shared.example.test/" };
      },
    }));
    await expect(createApi(transport, LOCAL).openShared("aquila")).rejects.toThrow(/another computer/i);
    expect(called).toBe(false);
  });

  it("refuses a shared workspace answer from another computer", async () => {
    const transport = createRouterTransport((router) => router.service(LibraryService, {
      openApp() {
        return { computer: { target: "mini", id: "other" }, state: AppState.ON, url: "https://aquila.shared.example.test/" };
      },
    }));
    await expect(createApi(transport, "mini").openShared("aquila")).rejects.toThrow(WrongComputerError);
  });
});
