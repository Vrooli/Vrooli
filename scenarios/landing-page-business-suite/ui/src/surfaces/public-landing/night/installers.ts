import { useCallback, useEffect, useRef, useState } from 'react';
import { Code, ConnectError } from '@connectrpc/connect';
import { requestDownload } from '../../../shared/api/downloads';
import type { DownloadAsset } from '../../../shared/api/types';
import { safeOwnerHref } from '../presentation/publicIntegration';
import type { VisitorSystem } from './browser';

export type DesktopSystem = Exclude<VisitorSystem, ''>;
export const SYSTEMS: readonly DesktopSystem[] = ['Windows', 'macOS', 'Linux'];
const PLATFORM: Record<DesktopSystem, string> = { Windows: 'windows', macOS: 'mac', Linux: 'linux' };

export const installersFor = (assets: readonly DownloadAsset[], system: DesktopSystem) => assets.filter(asset => asset.platform.toLowerCase() === PLATFORM[system]);

/** The file a visitor will look for in their downloads folder. */
export function fileName(asset: DownloadAsset): string {
  if (asset.artifact_filename) return asset.artifact_filename;
  const last = asset.artifact_url.split(/[?#]/)[0]?.split('/').pop() ?? '';
  return /\.\w+$/.test(last) ? last : 'the file';
}

export function fileKind(asset: DownloadAsset): string {
  return /\.(tar\.gz|\w+)$/i.exec(fileName(asset))?.[1]?.toLowerCase() ?? '';
}

export interface Step { title: string; note?: string }
/** What to do with the file, in the words the system itself uses. */
export function openingSteps(asset: DownloadAsset, system: DesktopSystem, name: string, unsigned: boolean): Step[] {
  const file = fileName(asset), kind = fileKind(asset);
  if (system === 'Windows') return [{ title: `Open ${file}` }, ...(unsigned ? [{ title: 'Choose “Run anyway”', note: 'Windows asks because this preview is not signed yet. Press “More info” first.' }] : []), { title: `Open ${name}`, note: 'It’s in the Start menu.' }];
  if (system === 'macOS') return [{ title: `Open ${file}`, note: `Then drag ${name} to Applications.` }, ...(unsigned ? [{ title: 'Allow it once', note: 'This preview is not signed yet. Go to System Settings, Privacy & Security, “Open Anyway”.' }] : []), { title: `Open ${name}` }];
  if (kind === 'deb' || kind === 'rpm') return [{ title: `Open ${file}`, note: 'Your software app installs it.' }, { title: 'Enter your password' }, { title: `Open ${name}`, note: 'It’s in your app list.' }];
  return [{ title: `Allow ${file} to run`, note: 'Right-click it, Properties, “Executable”.' }, { title: 'Double-click it' }, { title: 'Keep it', note: `Leave the file where you want ${name} to live.` }];
}

export type Fetching = { status: 'idle' | 'busy' | 'sent' } | { status: 'failed'; message: string; signIn?: boolean };

function explain(error: unknown): Fetching {
  const { code } = ConnectError.from(error);
  if (code === Code.Unauthenticated) return { status: 'failed', message: 'Sign in to download this one.', signIn: true };
  if (code === Code.PermissionDenied) return { status: 'failed', message: 'Your account doesn’t include this download.' };
  if (code === Code.FailedPrecondition || code === Code.NotFound || error instanceof ChangedRelease) return { status: 'failed', message: 'A newer version just came out. Reload the page to get it.' };
  return { status: 'failed', message: 'The download didn’t start. Try again.' };
}
class ChangedRelease extends Error {}

/** Hands the browser one file, without leaving the page or saying where it was asked for. */
function save(href: string): void {
  const link = document.createElement('a');
  link.href = href; link.rel = 'noreferrer'; link.referrerPolicy = 'no-referrer';
  link.click();
}

/**
 * Asks the owner for one exact release and starts it. The catalog's own URL is
 * never used, and an answer about any other release is refused.
 */
export function useInstaller(base: string): { state: Fetching; fetchInstaller: (asset: DownloadAsset) => Promise<boolean>; reset: () => void } {
  const [state, setState] = useState<Fetching>({ status: 'idle' });
  const turn = useRef(0);
  useEffect(() => () => { turn.current++; }, []);
  const reset = useCallback(() => { turn.current++; setState({ status: 'idle' }); }, []);
  const fetchInstaller = useCallback(async (asset: DownloadAsset) => {
    const mine = ++turn.current;
    setState({ status: 'busy' });
    try {
      const granted = await requestDownload(asset.app_key, asset.platform, undefined, { assetId: asset.id ?? 0 });
      if (turn.current !== mine) return false;
      const same = granted.id === asset.id && granted.bundle_key === asset.bundle_key && granted.app_key === asset.app_key && granted.platform === asset.platform
        && granted.release_version === asset.release_version && (!asset.checksum || granted.checksum === asset.checksum);
      const href = same ? safeOwnerHref(granted.artifact_url, base) : undefined;
      if (!href || /\/apps\/[^/]+(?:\/download)?(?:[?#]|$)/.test(href)) throw new ChangedRelease();
      save(href);
      setState({ status: 'sent' });
      return true;
    } catch (error) {
      if (turn.current === mine) setState(explain(error));
      return false;
    }
  }, [base]);
  return { state, fetchInstaller, reset };
}
