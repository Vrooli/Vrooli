import { Navigate, useParams } from "react-router-dom";

import { detailPath, useComputers, useLocalComputer } from "../api/surfaces";
import { Loading } from "../components/Feedback";

// The stable address other scenarios use to open one computer by its Bridge
// machine id.
export default function ByNode() {
  const { nodeId = "" } = useParams();
  const roster = useComputers();
  const local = useLocalComputer();
  if (roster.isLoading || local.isLoading) return <Loading />;
  if (local.data?.node_id === nodeId) {
    const screen = local.data.surface_id;
    return screen ? (
      <Navigate replace to={detailPath(screen)} />
    ) : (
      <Navigate replace to="/devices" state={{ missingComputer: "noScreen" }} />
    );
  }
  const found = roster.data?.computers.some((computer) => computer.id === nodeId);
  if (found) return <Navigate replace to={{ pathname: "/devices", search: "?computer=" + encodeURIComponent(nodeId) }} />;
  const unchecked = roster.isError || roster.data?.unavailable;
  return <Navigate replace to="/devices" state={{ missingComputer: unchecked ? "unchecked" : "unknown" }} />;
}
