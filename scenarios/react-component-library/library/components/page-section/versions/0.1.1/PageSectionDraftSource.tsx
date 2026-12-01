/**
 * @libraryId react-component-library:page-section
 * @displayName Page Section
 * @description Semantic section with heading, optional note and actions for page content
 * @version 0.1.1
 * @tags ["layout","content"]
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { forwardRef, type ReactNode } from "react";
import "./PageSectionDraftSource.css";

/** Semantic content section for a page. Leaves the child's surface to its caller. */
export interface PageSectionProps {
  title: ReactNode;
  actions?: ReactNode;
  children: ReactNode;
  id?: string;
  note?: ReactNode;
  className?: string;
}

export const PageSection = forwardRef<HTMLElement, PageSectionProps>(function PageSection(
  { title, actions, children, id, note, className },
  ref,
) {
  return (
    <section
      ref={ref}
      data-rcl-page-section=""
      aria-labelledby={id ? `${id}-title` : undefined}
      id={id}
      className={className}
    >
      <div data-rcl-page-section-heading="">
        <h2 id={id ? `${id}-title` : undefined}>{title}</h2>
        {actions}
      </div>
      {note ? <p data-rcl-page-section-note="">{note}</p> : null}
      {children}
    </section>
  );
});

export default PageSection;
