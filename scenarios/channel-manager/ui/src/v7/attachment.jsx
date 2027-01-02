import React, { useState } from "react";
import { FileCheck2, ImageOff, Video } from "lucide-react";

export function validMediaURL(input) {
  try {
    const url = new URL(input);
    return (
      url.protocol === "https:" &&
      url.hostname.includes(".") &&
      !url.username &&
      !url.password &&
      !/[\\\s]/.test(input)
    );
  } catch {
    return false;
  }
}

// A release reference never grants access to Asset Studio's artifact bytes.
export function Attachment({ mediaURL, released, art, alt, big = false }) {
  const [failed, setFailed] = useState(null);
  const video = art === 2;
  const available = !released && validMediaURL(mediaURL) && failed !== mediaURL;
  const Icon = released ? FileCheck2 : available ? Video : ImageOff;
  const label = released
    ? "Asset Studio · " + released
    : available
      ? "Video"
      : "Preview unavailable";
  const props = { src: mediaURL, onError: () => setFailed(mediaURL) };
  return (
    <div
      className={"art cm-attachment" + (big ? " big" : "")}
      title={alt || label}
    >
      {available && !video ? (
        <img
          {...props}
          loading="lazy"
          referrerPolicy="no-referrer"
          alt={alt || "Attached image"}
        />
      ) : available && big ? (
        <video
          {...props}
          muted
          preload="metadata"
          aria-label={alt || "Attached video"}
          controls
          playsInline
        />
      ) : (
        <div role="img" aria-label={label}>
          <Icon />
          {big && <small>{label}</small>}
        </div>
      )}
    </div>
  );
}
