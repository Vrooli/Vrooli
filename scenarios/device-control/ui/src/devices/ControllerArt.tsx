import { useId } from "react";
import type { ControllerLayout } from "../live/controller";
import { ControllerArtwork } from "./ControllerArtwork";

/** Shared soft-pastel controller illustration framed like the other connection
 * illustrations with a pastel gradient, grounded shadow and gentle float. */
export function ControllerArt({ layout = "xbox" }: { layout?: ControllerLayout }) {
  const id = useId().replace(/:/g, "");
  return (
    <div className="controller-art-card" data-layout={layout} style={{ ["--controller-id" as string]: id }}>
      <span className="controller-art-halo" aria-hidden="true" />
      <span className="controller-art-shadow" aria-hidden="true" />
      <div className="controller-art-device connect-float" data-layout={layout}>
        <ControllerArtwork layout={layout} />
      </div>
      <span className="controller-art-spark spark-one" aria-hidden="true" />
      <span className="controller-art-spark spark-two" aria-hidden="true" />
      <span className="controller-art-spark spark-three" aria-hidden="true" />
    </div>
  );
}
