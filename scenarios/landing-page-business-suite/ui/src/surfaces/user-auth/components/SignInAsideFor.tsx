import type { SignInPresentation, AppAsideProps } from '../apps/registry';
import { SignInAside } from './SignInAside';

/** The registered app's aside, or the generic one for any other sign-in. */
export function SignInAsideFor({ presentation, siteName, stage }: { presentation: SignInPresentation; siteName: string; stage: AppAsideProps['stage'] }) {
  const { app } = presentation;
  if (!app) return <SignInAside appName={siteName} />;
  return <app.Aside app={app} purpose={presentation.purpose} stage={stage} />;
}
