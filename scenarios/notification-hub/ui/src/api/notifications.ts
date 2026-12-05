import { createClient, type Client } from "@connectrpc/connect";
import { createScenarioConnectTransport } from "@vrooli/api-base";
import { ConversationsService } from "@vrooli/proto-types/notification-hub/v1/conversations/conversations_pb";
import { DeliveryService } from "@vrooli/proto-types/notification-hub/v1/delivery/delivery_pb";
import { IdentityService } from "@vrooli/proto-types/notification-hub/v1/identity/identity_pb";
import { NotificationsService } from "@vrooli/proto-types/notification-hub/v1/notifications/notifications_pb";
import { RecipientsService } from "@vrooli/proto-types/notification-hub/v1/recipients/recipients_pb";
import { AppDeliveryService } from "@vrooli/proto-types/notification-hub/v1/appdelivery/appdelivery_pb";
import { currentSessionGeneration } from "./sessionGeneration";

const TEST_MODE_QUERY = "vrooli_test_mode";
const TEST_MODE_HEADER = "X-Vrooli-Test-Mode";
const E4_FIXTURE_HEADER = "X-Notification-Hub-E4-Fixture";
export const ROUTED_TEST_LEASE_EXPIRED_EVENT = "notification-hub:routed-test-lease-expired";
const TEST_LEASE_STATE_HEADER = "X-Vrooli-Test-Lease-State";

function isRoutedTestMode(): boolean {
  return typeof window !== "undefined" && new URLSearchParams(window.location.search).get(TEST_MODE_QUERY) === "1";
}

/**
 * The owner session is an HttpOnly same-origin cookie set by the hub's
 * IdentityService; the browser sends it on every same-origin call and page
 * scripts never see the token. The header tells sign-in not to echo tokens
 * into a response body.
 */
export const sessionFetch: typeof fetch = (input, init) => {
  const sessionGeneration = currentSessionGeneration();
  const headers = new Headers(input instanceof Request ? input.headers : undefined);
  new Headers(init?.headers).forEach((value, name) => headers.set(name, value));
  headers.set("X-Vrooli-Browser-Session", "1");
  if (isRoutedTestMode()) {
    headers.set(TEST_MODE_HEADER, "1");
    const search = new URLSearchParams(window.location.search);
    const e4Fixture = search.get("e4_fixture");
    if (e4Fixture === "decision-links-phone") headers.set(E4_FIXTURE_HEADER, e4Fixture);
  }
  return fetch(input, { ...init, headers, credentials: "same-origin" }).then((response) => {
    if (response.status === 503 && isRoutedTestMode() && response.headers.get(TEST_LEASE_STATE_HEADER) === "inactive") {
      window.dispatchEvent(new Event(ROUTED_TEST_LEASE_EXPIRED_EVENT));
    }
    // A failed step-up is not evidence that the existing Hub session expired.
    const requestUrl = input instanceof Request ? input.url : String(input);
    const isStepUp = /\/AnswerRootWithPassword(?:[?#]|$)/.test(requestUrl);
    if (response.status === 401 && typeof window !== "undefined" && !isStepUp && sessionGeneration === currentSessionGeneration()) {
      window.dispatchEvent(new Event("notification-hub:session-expired"));
    }
    return response;
  });
};

const transport = createScenarioConnectTransport({ fetch: sessionFetch });

export type DeliveryAttemptRead = {
  channel: string;
  attempt: number;
  outcome: string;
  reason?: string;
  next_attempt_at?: string;
  created_at: string;
};

export async function getDeliveryAttempts(notificationId: string, limit = 100): Promise<{ attempts: DeliveryAttemptRead[]; truncated: boolean }> {
  const response = await sessionFetch(`/api/v1/notifications/${encodeURIComponent(notificationId)}/attempts?limit=${limit}`);
  if (!response.ok) throw new Error(`attempt read failed (${response.status})`);
  return response.json() as Promise<{ attempts: DeliveryAttemptRead[]; truncated: boolean }>;
}

export const notificationsClient: Client<typeof NotificationsService> = createClient(NotificationsService, transport);
export const deliveryClient: Client<typeof DeliveryService> = createClient(DeliveryService, transport);
export const recipientsClient: Client<typeof RecipientsService> = createClient(RecipientsService, transport);
export const appDeliveryClient: Client<typeof AppDeliveryService> = createClient(AppDeliveryService, transport);
export const conversationsClient: Client<typeof ConversationsService> = createClient(ConversationsService, transport);
export const identityClient: Client<typeof IdentityService> = createClient(IdentityService, transport);

export class PushWorkerNotReadyError extends Error {
  constructor() {
    super("Chimesail's service worker did not activate");
  }
}

export async function sendBrowserPushTest(endpoint: string): Promise<"accepted" | "expired" | "rateLimited"> {
  const response = await sessionFetch("/api/v1/recipients/push-test", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ endpoint }),
  });
  if (response.status === 404 || response.status === 410) return "expired";
  if (response.status === 429) return "rateLimited";
  if (!response.ok) throw new Error("Push test was not accepted");
  return "accepted";
}

export async function registerBrowserPushSubscription(applicationServerKey: BufferSource, replaceExisting = false): Promise<PushSubscriptionJSON> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  let registration: ServiceWorkerRegistration;
  try {
    registration = await Promise.race([
      navigator.serviceWorker.ready,
      new Promise<never>((_, reject) => {
        timer = setTimeout(() => reject(new PushWorkerNotReadyError()), 8_000);
      }),
    ]);
  } finally {
    clearTimeout(timer);
  }
  if (replaceExisting) {
    const existing = await registration.pushManager.getSubscription();
    if (existing && !(await existing.unsubscribe()) && await registration.pushManager.getSubscription()) {
      throw new Error("browser could not replace its expired push subscription");
    }
  }
  const subscription = await registration.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey });
  const json = subscription.toJSON();
  if (!json.endpoint || !json.keys?.p256dh || !json.keys.auth) {
    throw new Error("browser returned an incomplete push subscription");
  }
  await recipientsClient.registerPushSubscription({
    endpoint: json.endpoint,
    p256dh: json.keys.p256dh,
    auth: json.keys.auth,
    origin: window.location.origin,
  });
  return json;
}
