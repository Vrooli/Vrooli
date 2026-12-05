import { MermaidDiagram, type MermaidDiagramProps } from "./mermaid-diagram";

/** The Open action only exists when the host passes a handler, which args cannot carry. */
export function Openable({ args }: { args: MermaidDiagramProps }) {
  return <MermaidDiagram {...args} onMermaidOpen={() => undefined} />;
}
