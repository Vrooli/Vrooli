import { useEffect, useRef } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";

export function TimelineDetailClose({ active, label, className, onClose }: {
  active: boolean;
  label: string;
  className?: string;
  onClose: () => void;
}) {
  const button = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    // The portalled details can mount a frame after the trigger opens.
    if (active) button.current?.focus({ preventScroll: true });
  }, [active]);

  return <Button ref={button} type="button" variant="ghost" size="icon" shape="pill" className={className} onClick={onClose} aria-label={label}>×</Button>;
}
