import React from "react";

export default function PurposeFilter({ value, onChange }) {
  return (
    <select aria-label="Work purpose" value={value} onChange={(event) => onChange(event.target.value)}>
      <option value="concept">Film concepts</option>
      <option value="showcase">Style showcases</option>
      <option value="supporting">Supporting material</option>
      <option value="unclassified">Unclassified</option>
      <option value="">All purposes</option>
    </select>
  );
}
