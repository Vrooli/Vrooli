/**
 * @libraryId react-component-library:FileUpload
 * @displayName File Upload
 * @description Accessible file-picker action that preserves browser FileList through selection and clears it for same-file reselection.
 * @version 0.1.0
 * @tags ["form","file"]
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { useRef, type ChangeEvent, type ReactNode } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";

export interface FileUploadProps {
  accept?: string;
  multiple?: boolean;
  disabled?: boolean;
  children: ReactNode;
  onFiles: (files: FileList) => void | Promise<void>;
}

export function FileUpload({
  accept,
  multiple = false,
  disabled = false,
  children,
  onFiles,
}: FileUploadProps) {
  const inputRef = useRef<HTMLInputElement>(null);

  async function handleChange(event: ChangeEvent<HTMLInputElement>) {
    const input = event.currentTarget;
    if (!input.files?.length) return;
    try {
      await onFiles(input.files);
    } finally {
      input.value = "";
    }
  }

  return (
    <span data-rcl-file-upload="true">
      <input
        accept={accept}
        aria-hidden="true"
        disabled={disabled}
        hidden
        multiple={multiple}
        onChange={(event) => void handleChange(event)}
        ref={inputRef}
        tabIndex={-1}
        type="file"
      />
      <Button
        disabled={disabled}
        onClick={() => inputRef.current?.click()}
        shape="square"
        size="sm"
        type="button"
        variant="secondary"
      >
        {children}
      </Button>
    </span>
  );
}
