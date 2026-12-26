import type { ComponentType } from 'react';
import type { SignInContext } from '../../../shared/api';
import { presentationKey } from '../lib/signInContext';
import { aquila } from './aquila/presentation';

/**
 * Why a person is signing in. A presentation hint carried by `purpose=`: it
 * changes the headline and the aside, never which checks run.
 */
export type SignInPurpose = 'credits';
const PURPOSES: readonly SignInPurpose[] = ['credits'];

/** Card copy for a purpose. `{app}` is replaced with the app's name. */
export interface PurposeCopy {
  headline: string;
  lede: string;
}

/** The aside drawn beside the card for one registered app. */
export interface AppAsideProps {
  app: AppPresentation;
  purpose?: SignInPurpose;
  /** The sign-in step on screen, so an aside can show where the person is. */
  stage: 'start' | 'verify' | 'done';
}

/**
 * One first-party app's sign-in presentation, keyed by the same client id the
 * account service registers (lpbsidentity hostedClients: `web-console` …).
 */
export interface AppPresentation {
  /** Registered client id, sent as `client=`. */
  id: string;
  /** Display name. Replaces the free-text `app=` parameter for this client. */
  name: string;
  /** The aside. Animated SVG painted from CSS custom properties. */
  Aside: ComponentType<AppAsideProps>;
  /** Accent tokens, scoped to the aside element. */
  accent: Record<`--${string}`, string>;
  /** Card copy per purpose; falls back to the generic purpose copy. */
  purposes?: Partial<Record<SignInPurpose, Partial<PurposeCopy>>>;
}

const GENERIC_PURPOSE_COPY: Record<SignInPurpose, PurposeCopy> = {
  credits: {
    headline: 'Sign in to add credits',
    lede: 'Sign in or create your account to add credits.',
  },
};

/** Registered apps. Add an entry to give another client its own sign-in. */
export const APP_PRESENTATIONS: Readonly<Record<string, AppPresentation>> = {
  [aquila.id]: aquila,
};

export function appPresentationFor(client: string | null | undefined): AppPresentation | undefined {
  const key = presentationKey(client);
  return key && Object.prototype.hasOwnProperty.call(APP_PRESENTATIONS, key) ? APP_PRESENTATIONS[key] : undefined;
}

export function signInPurpose(value: string | null | undefined): SignInPurpose | undefined {
  return PURPOSES.find((purpose) => purpose === value);
}

export interface SignInPresentation {
  app?: AppPresentation;
  /** What the page calls the app: registry name, else the app's own text. */
  appName: string;
  purpose?: SignInPurpose;
  /** Card headline and lede for the purpose, when there is one. */
  copy?: PurposeCopy;
}

/**
 * Resolves how a sign-in should look. App flows read the stored context, so a
 * link opened from the email keeps the same look; browser sign-ins read the
 * page URL. An unregistered `client` falls back to the generic page.
 */
export function resolveSignInPresentation(input: { context?: SignInContext; search?: URLSearchParams; fallbackName: string }): SignInPresentation {
  const { context, search, fallbackName } = input;
  const app = appPresentationFor(context?.client ?? search?.get('client'));
  const purpose = signInPurpose(context?.purpose ?? search?.get('purpose'));
  const appName = app?.name ?? context?.app ?? fallbackName;
  const copy = purpose ? fillCopy({ ...GENERIC_PURPOSE_COPY[purpose], ...app?.purposes?.[purpose] }, appName) : undefined;
  return { app, appName, purpose, copy };
}

function fillCopy(copy: PurposeCopy, appName: string): PurposeCopy {
  const fill = (text: string) => text.split('{app}').join(appName);
  return { headline: fill(copy.headline), lede: fill(copy.lede) };
}
