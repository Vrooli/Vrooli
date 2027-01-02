import { useParams } from "react-router-dom";

import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { ConceptDetail } from "../features/concepts/ConceptDetail";
import { ConceptList } from "../features/concepts/ConceptList";
import { ConceptWall } from "../features/concepts/ConceptWall";
import { useTranslation } from "../i18n";
import { StudioFrame } from "../layout/StudioFrame";

/** Every book idea in progress. The sidebar lists them; the surface shows one, or all of their covers. */
export function ConceptsPage({ library = false }: { library?: boolean }) {
  const mode = library ? "library" : "concepts";
  const { t } = useTranslation();
  const { key } = useParams();
  return (
    <div data-testid={selectors.pages.concepts} className="studio-route">
      <StudioFrame section={mode} phoneRoot={library ? "main" : "list"} listLabel={t(library ? strings.concepts.library : strings.concepts.listLabel)} hasDetail={Boolean(key)} list={<ConceptList mode={mode} selectedKey={key} />}>
        {key ? <ConceptDetail conceptKey={key} origin={mode} /> : <ConceptWall mode={mode} />}
      </StudioFrame>
    </div>
  );
}
