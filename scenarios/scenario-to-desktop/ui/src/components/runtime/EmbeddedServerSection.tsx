import { Input } from "@vrooli/react-component-library/Input/1";
import { Label } from "../ui/label";
import { DEFAULT_LOCAL_API_ENDPOINT } from "../../store/formTypes";

interface EmbeddedServerSectionProps {
  serverPort: number;
  onServerPortChange: (port: number) => void;
  localServerPath: string;
  onLocalServerPathChange: (path: string) => void;
  localApiEndpoint: string;
  onLocalApiEndpointChange: (endpoint: string) => void;
}

export function EmbeddedServerSection({
  serverPort,
  onServerPortChange,
  localServerPath,
  onLocalServerPathChange,
  localApiEndpoint,
  onLocalApiEndpointChange,
}: EmbeddedServerSectionProps) {
  return (
    <div className="rounded-lg border border-[color:var(--color-warning-yellow-800)] bg-[color:var(--color-warning-yellow-950)]/10 p-4 space-y-3">
      <p className="text-sm text-[color:var(--color-warning-yellow-200)]">
        Embedded servers require more manual work. Make sure the scenario's API
        can run within the wrapper (Node script or executable) and that resource
        usage fits the target machine.
      </p>
      <div className="grid gap-3 sm:grid-cols-2">
        <div>
          <Label htmlFor="serverPort">Server Port</Label>
          <Input
            id="serverPort"
            type="number"
            value={serverPort}
            onChange={(e) => {
              onServerPortChange(Number(e.target.value));
            }}
            min={1}
          />
        </div>
        <div>
          <Label htmlFor="localServerPath">Server Entry</Label>
          <Input
            id="localServerPath"
            value={localServerPath}
            onChange={(e) => {
              onLocalServerPathChange(e.target.value);
            }}
            placeholder="ui/server.js"
          />
        </div>
      </div>
      <div>
        <Label htmlFor="localApiEndpoint">API Endpoint</Label>
        <Input
          id="localApiEndpoint"
          value={localApiEndpoint}
          onChange={(e) => {
            onLocalApiEndpointChange(e.target.value);
          }}
          placeholder={DEFAULT_LOCAL_API_ENDPOINT}
        />
      </div>
    </div>
  );
}
