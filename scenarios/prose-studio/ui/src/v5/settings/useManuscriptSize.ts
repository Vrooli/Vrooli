import "./size.css";
import { useEffect, useState } from "react";
const key = "prose.manuscriptSize";
function read() {
  try {
    const v = localStorage.getItem(key);
    return v === "1" || v === "2" ? v : "0";
  } catch {
    return "0";
  }
}
export function useManuscriptSize() {
  const [size, setSize] = useState(read);
  useEffect(() => {
    const update = () => setSize(read());
    window.addEventListener("storage", update);
    window.addEventListener(key, update);
    return () => {
      window.removeEventListener("storage", update);
      window.removeEventListener(key, update);
    };
  }, []);
  useEffect(() => {
    document.documentElement.dataset.manuscriptSize = size;
  }, [size]);
  return {
    size,
    save: (value: string) => {
      try {
        localStorage.setItem(key, value);
      } catch {
        throw new Error(
          "This browser blocked display storage. Allow storage to save your preferences.",
        );
      }
      window.dispatchEvent(new Event(key));
    },
  };
}
