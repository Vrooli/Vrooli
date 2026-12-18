import { useEffect } from "react";
import {
  ToastManagerProvider,
  useToastActions,
} from "@vrooli/react-component-library/ToastManager/1";
import { Toast, type ToastProps } from "./Toast";

type StoryProps = { args: ToastProps };
type ToastInput = Parameters<ReturnType<typeof useToastActions>["push"]>[0];

/** A path with no spaces: the shape of text a failure notice actually carries. */
const UNBROKEN =
  "git push failed: /home/runner/work/repository/packages/react-component-library/dist/components/Toast/versions/1.0.11/Toast.js";

/** Toast renders whatever its manager holds, so each scene is a set of pushed notices. */
const SCENES = {
  single: [
    {
      id: "error",
      tone: "error",
      title: "Push to origin/agi failed",
      message: "Permission denied (publickey).",
      durationMs: 0,
    },
  ],
  tones: [
    { id: "info", tone: "info", title: "Checking remote", durationMs: 0, dismissible: false },
    { id: "success", tone: "success", title: "Pushed to origin/agi", durationMs: 0 },
    {
      id: "warning",
      tone: "warning",
      title: "Remote has 4 new commits",
      message: "Pull before pushing.",
      durationMs: 0,
    },
    {
      id: "error",
      tone: "error",
      title: "Push to origin/agi failed",
      message: "git push timed out before the transfer finished.",
      durationMs: 0,
    },
  ],
  action: [
    {
      id: "retry",
      tone: "error",
      title: "Push to origin/agi failed",
      durationMs: 0,
      action: { label: "Try again", onSelect: () => undefined },
    },
  ],
  long: [
    {
      id: "long",
      tone: "error",
      title: "Push to origin/agi failed",
      message: UNBROKEN,
      durationMs: 0,
      action: { label: "Try again", onSelect: () => undefined },
    },
  ],
  empty: [],
} satisfies Record<string, ToastInput[]>;

function Scene({ args, toasts }: StoryProps & { toasts: readonly ToastInput[] }) {
  const { push } = useToastActions();
  useEffect(() => {
    toasts.forEach((toast) => push(toast));
  }, [push, toasts]);
  return <Toast {...args} />;
}

function Stage({ args, scene }: StoryProps & { scene: keyof typeof SCENES }) {
  return (
    <ToastManagerProvider maxVisible={4}>
      <Scene args={args} toasts={SCENES[scene]} />
    </ToastManagerProvider>
  );
}

export const Single = ({ args }: StoryProps) => <Stage args={args} scene="single" />;
export const Tones = ({ args }: StoryProps) => <Stage args={args} scene="tones" />;
export const WithAction = ({ args }: StoryProps) => <Stage args={args} scene="action" />;
export const LongMessage = ({ args }: StoryProps) => <Stage args={args} scene="long" />;
export const Empty = ({ args }: StoryProps) => <Stage args={args} scene="empty" />;
