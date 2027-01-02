/**
 * @libraryId react-component-library:page-section
 * @displayName Page Section
 * @description Responsive semantic page section with shared heading composition and body layout
 * @version 0.1.2-draft.1
 * @tags ["layout","content"]
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import type { ReactNode } from "react";
import { PageHeader } from "@vrooli/react-component-library/PageHeader/2";
import "./PageSectionDraftSource.css";

export interface PageSectionProps {
  title: ReactNode;
  children: ReactNode;
  description?: ReactNode;
  eyebrow?: ReactNode;
  leading?: ReactNode;
  actions?: ReactNode;
  headingId: string;
  headingLevel?: 1 | 2;
  testId?: string;
  readingWidth?: "none" | "list" | "wide";
  layout?: "content" | "scroll" | "fill";
  spacing?: "comfortable" | "compact";
  padding?: "none" | "page";
  mobileBleed?: boolean;
  mobileLabel?: string;
  className?: string;
}

/** Page-owned title semantics and responsive section frame around route content. */
export function PageSection({
  title,
  children,
  description,
  eyebrow,
  leading,
  actions,
  headingId,
  headingLevel = 2,
  testId,
  readingWidth = "none",
  layout = "content",
  spacing = "comfortable",
  padding = "none",
  mobileBleed = false,
  mobileLabel,
  className,
}: PageSectionProps) {
  return (
    <section
      data-rcl-page-section=""
      data-layout={layout}
      data-reading-width={readingWidth}
      data-spacing={spacing}
      data-padding={padding}
      data-mobile-bleed={mobileBleed || undefined}
      data-testid={testId}
      aria-labelledby={headingId}
      aria-label={mobileBleed ? mobileLabel : undefined}
      className={className}
    >
      {leading ? <div data-rcl-page-section-leading="">{leading}</div> : null}
      <PageHeader
        title={title}
        description={description}
        eyebrow={eyebrow}
        actions={actions}
        level={headingLevel}
        density={spacing}
        headingId={headingId}
        className="rcl-page-section__header"
      />
      {layout === "fill" ? (
        <div data-rcl-page-section-content="">{children}</div>
      ) : children}
    </section>
  );
}

export default PageSection;
