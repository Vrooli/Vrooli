import { Input } from "@vrooli/react-component-library/Input/1";
import { QRCodeSVG } from "qrcode.react";
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Stack } from "@vrooli/react-component-library/Stack/1";
import { Inline } from "@vrooli/react-component-library/Inline/1";
import { HomeScreenGuide, phonePlatform } from "@vrooli/react-component-library/HomeScreenGuide/1";
import { authenticatedRestFetch } from "../../api/client";
import { distributionPolicy } from "../../lib/distribution";

interface Access { address?: string; canRegister?: boolean; protected: boolean; exposed: boolean; publicUrl: string; managerUrl?: string; leaseId?: string }
async function access(change?: {action: "enable" | "disable" | "register"; domain?: string; leaseId?: string}): Promise<Access> {
  const response = await authenticatedRestFetch("/api/v1/phone-access", change && {
    method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(change),
  });
  if (response.status === 400 && change?.action === "register") throw new Error("Enter only your domain, such as example.com.");
  if (response.status === 409) throw new Error("This address has changed. Check again before continuing.");
  if (!response.ok) throw new Error(response.status === 401 || response.status === 403
    ? "Open Web Console on the host computer and sign in to manage phone access."
    : "Check that Tunnel Manager is running and has a protected route for Web Console.");
  return response.json();
}

export function phoneLink(value?: string, local = false) {
  try {
    const url = new URL(value ?? "");
    if (url.username || url.password || url.hash || url.search) return;
    if (local ? ["localhost", "127.0.0.1", "[::1]"].includes(url.hostname) && ["http:", "https:"].includes(url.protocol)
      : url.protocol === "https:") return url.href;
  } catch { return; }
}

export default function PhoneSection({open}: {open: boolean}) {
  const mobile = !!phonePlatform(navigator.userAgent, navigator.maxTouchPoints);
  const enabled = open && distributionPolicy.phoneAccess && !mobile &&
    (window.location.protocol !== "https:" || !!phoneLink(window.location.origin, true));
  const state = useQuery({queryKey: ["phone-access"], queryFn: () => access(), enabled, retry: false, refetchInterval: enabled ? 30000 : false});
  const change = useMutation({mutationFn: access, onSuccess: () => state.refetch()});
  const [domain, setDomain] = useState("");
  const [copy, setCopy] = useState("");
  if (!distributionPolicy.phoneAccess) return null;
  // Share only a clean origin. Never encode session paths, fragments or credentials.
  const current = phoneLink(window.location.origin);
  const hosted = current && !phoneLink(current, true) && window.top === window ? current : undefined;
  const link = hosted || (state.data?.protected && state.data.exposed && phoneLink(state.data.publicUrl));
  const manager = phoneLink(state.data?.managerUrl, true);
  const error = change.error ?? state.error;
  return <Stack gap="lg" measure="content">
    {!mobile && <>
      <strong>{link ? "Scan with your phone’s camera" : "Connect to this computer"}</strong>
      <span>Keep this computer awake. Your phone uses the same sessions and files, even away from home.</span>
      {state.isLoading && <span role="status">Checking access…</span>}
      {error && <span role="alert">{error.message}</span>}
      {link ? <>
        <Inline gap="lg" align="center">
          <QRCodeSVG value={link} size={160} marginSize={4} title="Open Web Console on your phone" />
          <Stack gap="sm" style={{overflowWrap:"anywhere", minWidth:0}}>
            <strong>{link}</strong>
            <span>Sign in on your phone. The code contains only the address.</span>
          </Stack>
        </Inline>
        <Inline gap="sm">
          <Button onClick={async () => {
            try { await navigator.clipboard.writeText(link); setCopy("Address copied"); }
            catch { setCopy("Select the address above to copy it."); }
          }}>Copy address</Button>

        </Inline>
        <span role="status">{copy}</span>
      </> : state.data?.canRegister ? <Stack gap="md">
        <label htmlFor="phone-domain">Your Cloudflare domain</label>
        <Input id="phone-domain" autoComplete="off" placeholder="example.com" value={domain}
          onChange={event => setDomain(event.currentTarget.value)} />
        <span style={{overflowWrap:"anywhere"}}>Save web-console.{domain.trim().toLowerCase() || "example.com"} for this computer. Access stays off until you turn it on.</span>
        <Button disabled={!domain.trim() || change.isPending || state.isFetching}
          onClick={() => change.mutate({action: "register", domain:domain.trim()})}>
          {change.isPending ? "Saving…" : "Save address"}
        </Button>
      </Stack> : state.data && !state.data.protected ? <Stack gap="sm">
        {state.data.address && <strong style={{overflowWrap:"anywhere"}}>{state.data.address}</strong>}
        <span>Restrict this address to your account in Cloudflare Access, then check sign-in protection.</span>
        <a href="https://one.dash.cloudflare.com/" target="_blank" rel="noreferrer">Open Cloudflare Access</a>
        <Button disabled={state.isFetching} onClick={() => void state.refetch()}>Check sign-in protection</Button>
      </Stack> : state.data?.exposed ? <span>Check your HTTPS address in Tunnel Manager.</span> : state.data && <>
        <span>Use your protected address for one hour. Anyone with the address can reach the sign-in page.</span>
        <Button disabled={change.isPending || state.isFetching} onClick={() => change.mutate({action: "enable"})}>
          {change.isPending ? "Connecting…" : "Allow access for one hour"}
        </Button>
      </>}
      {state.data?.leaseId && <Button variant="secondary" disabled={change.isPending}
        onClick={() => change.mutate({action: "disable", leaseId: state.data?.leaseId})}>End temporary access</Button>}
      {error && <Button variant="secondary" onClick={() => { change.reset(); void state.refetch(); }}>Check again</Button>}
      <details open={!!state.error || state.data?.protected === false}>
        <summary>Connect over Wi-Fi or use your own domain</summary>
        <Stack gap="md">
          <span>On the same Wi-Fi? If this computer already has a private HTTPS address, open it in your desktop browser and scan the code there. A localhost address only works on this computer.</span>
          <span>For access away from home, connect a domain you own to Cloudflare.</span>
          <a href="https://dash.cloudflare.com/" target="_blank" rel="noreferrer">Open Cloudflare</a>
          <span>In Tunnel Manager, connect your Cloudflare account and verify your credentials. Verify sign-in before sharing the address.</span>
          {manager && <a href={new URL("/settings?phone=web-console", manager).href} target="_blank" rel="noreferrer">Set up Web Console in Tunnel Manager</a>}
        </Stack>
      </details>
    </>}
    <strong>Add to Home Screen</strong>
    <HomeScreenGuide appName="Web Console" />
  </Stack>;
}
