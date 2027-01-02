// Failure delivery must work when auth or the request client itself fails.
// Keep this transport same-origin and independent of the reporting pipeline.
import { toJsonString } from "@bufbuild/protobuf";
import {
  ClientFailureReportSchema,
  type ClientFailureReport,
} from "@vrooli/proto-types/web-console/v1/errors/errors_pb";

const endpoint = "/api/v1/client-failures";
const contentType = "application/json";

function encode(report: ClientFailureReport) {
  return toJsonString(ClientFailureReportSchema, report, { useProtoFieldName: true });
}

export function postClientFailure(report: ClientFailureReport, signal: AbortSignal): Promise<Response> {
  return fetch(endpoint, {
    method: "POST",
    headers: { "Content-Type": contentType },
    credentials: "same-origin",
    mode: "same-origin",
    redirect: "error",
    keepalive: true,
    signal,
    body: encode(report),
  });
}

export function beaconClientFailure(report: ClientFailureReport): boolean {
  return navigator.sendBeacon(endpoint, new Blob([encode(report)], { type: contentType }));
}
