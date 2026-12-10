import { useEffect, useState, type CSSProperties, type ReactNode } from "react";
import { Button } from "@vrooli/react-component-library/Button/2.2.14";

export function PreviewToggleButton({
  initialPressed,
  denseTapTarget,
  style,
  children,
}: {
  initialPressed: boolean;
  denseTapTarget: boolean;
  style: CSSProperties | undefined;
  children: ReactNode;
}) {
  const [pressed, setPressed] = useState(initialPressed);
  useEffect(() => setPressed(initialPressed), [initialPressed]);
  return (
    <Button
      variant="secondary"
      size="md"
      shape="square"
      density="compact"
      denseTapTarget={denseTapTarget}
      aria-pressed={pressed}
      onClick={() => setPressed((current) => !current)}
      style={style}
    >
      {children}
    </Button>
  );
}
