import { Fragment } from "react";
import { sentence } from "../../lib/words";

const ADDRESS = /(https?:\/\/[^\s<>"']*[^\s<>"'.,;:!?)])/;

/** Words from the API, with every address in them as a link. */
export const Linked = ({ children }: { children: string }) => (
  <>{sentence(children).split(ADDRESS).map((piece, at) => (at % 2 ? <a key={at} className="textlink" href={piece} target="_blank" rel="noreferrer">{piece}</a> : <Fragment key={at}>{piece}</Fragment>))}</>
);
