import React from "react";
import { createRoot } from "react-dom/client";
import { SearchInput } from "../../../../packages/react-component-library/dist/components/SearchInput/versions/1.2.5/SearchInput.js";
import { story_devices } from "../../../../templates/video/craft/pipeline/style-dimensions.json";
import { joins } from "../../../../templates/video/craft/reference/shots.json";
let root;
window.mountSearch = (target, query, update) => {
  root?.unmount();
  root = createRoot(target);
  root.render(
    React.createElement(SearchInput, {
      appearance: "toolbar",
      shape: "rounded",
      size: "lg",
      placeholder: "Search films, formats or cuts",
      defaultValue: query,
      "aria-label": "Search works",
      onValueChange: update,
    }),
  );
};
import Settings from "./settings.jsx";
let settings;
window.unmountSettings = () => {
  settings?.unmount();
  settings = null;
};
window.showSettings = () => {
  settings = createRoot(document.getElementById("app"));
  settings.render(
    <Settings
      api={async (path, options) => {
        const response = await fetch(path, {
          ...options,
          headers: { "Content-Type": "application/json" },
        });
        if (!response.ok) throw Error("Review settings unavailable");
        return response.json();
      }}
    />,
  );
};
window.filmIdeas = {
  stories: story_devices,
  joins: joins.filter((join) => join.needs === "any"),
};
window.startStudio();
