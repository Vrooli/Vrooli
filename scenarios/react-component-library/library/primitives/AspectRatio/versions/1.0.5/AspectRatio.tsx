/**
 * @libraryId react-component-library:AspectRatio
 * @displayName AspectRatio
 * @description The media-layout primitive reserving stable space ahead of content so a loading image or embed cannot shift the surrounding layout.
 * @version 1.0.5
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:AspectRatio
 * @vrooliComponentSourceSlot primitives.aspect-ratio */
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";

import type { CSSProperties, HTMLAttributes, ReactNode } from "react";

const styles = `
[data-rcl-aspect-ratio] { position: relative; display: block; inline-size: 100%; overflow: hidden; background: var(--color-surface-muted); }
[data-rcl-aspect-ratio] > [data-rcl-aspect-ratio-content] { inline-size: 100%; block-size: 100%; min-inline-size: 0; min-block-size: 0; }
`;

export interface AspectRatioProps extends HTMLAttributes<HTMLDivElement> {
  children?: ReactNode;
  ratio?: number | string;
  contentStyle?: CSSProperties;
}

export const AspectRatio = withClassName(function AspectRatio({
  children,
  contentStyle,
  ratio = "16 / 9",
  style,
  ...props
}: AspectRatioProps) {
  // The ratio is a prop, so it cannot live in the stylesheet. /* computed-style-ok */
  const frameStyle = { aspectRatio: ratio, ...style };
  return (
    <>
      <StyleSheet libraryId="react-component-library:AspectRatio" version="1.0.5" css={styles} />
      <div
        data-testid="primitives.aspect-ratio"
        {...props}
        data-rcl-aspect-ratio
        style={frameStyle}
      >
        <div data-rcl-aspect-ratio-content style={contentStyle}>
          {children}
        </div>
      </div>
    </>
  );
});
