import { useEffect } from "react";
import { MotionPrimitive, useMotionValue, type MotionPrimitiveProps } from "./MotionPrimitive";

type StoryProps = { args: MotionPrimitiveProps };

/** An element whose offset is driven by a motion value set right after mount. */
export function Driven({ args }: StoryProps) {
  const offset = useMotionValue<string | number>("0px");
  useEffect(() => offset.set("var(--space-xl)"), [offset]);
  return <MotionPrimitive {...args} motionValues={{ "--rcl-motion-demo-offset": offset }} />;
}
