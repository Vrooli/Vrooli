// Multipart file uploads for session attachments (images, video, audio, PDF,
// archives, text/code). Stays on plain HTTP because Connect-RPC binary payloads
// are not yet wired for this path.

import { authenticatedRestRequest } from "./client";

export async function uploadFile(sessionId: string, file: File | Blob, filename?: string): Promise<string> {
  const formData = new FormData();
  formData.append("file", file, filename ?? (file instanceof File ? file.name : "upload"));
  const res = await authenticatedRestRequest(`/api/v1/sessions/${encodeURIComponent(sessionId)}/upload`, { method: "POST", body: formData }, "File upload failed");
  const data = (await res.json()) as { path: string };
  return data.path;
}
