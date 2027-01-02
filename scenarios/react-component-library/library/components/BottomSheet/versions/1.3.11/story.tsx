import { useState } from "react";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { Icon } from "@vrooli/react-component-library/Icon/1";
import { BottomSheet } from "./BottomSheet";

export function LeadingBack() {
  const [details, setDetails] = useState(true);
  return (
    <BottomSheet
      open
      title={details ? "Choose a paper size" : "Export plan"}
      closeLabel="Dismiss export sheet"
      headerLeading={
        details ? (
          <IconButton aria-label="Back to export plan" size="lg" onClick={() => setDetails(false)}>
            <Icon name="arrowStart" />
          </IconButton>
        ) : undefined
      }
      contentPadding="comfortable"
    >
      {details ? "A4 and US Letter are available." : "Download a printable copy of the plan."}
    </BottomSheet>
  );
}
