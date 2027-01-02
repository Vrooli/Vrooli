import type { Mark } from "../../api/studio";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { coverStyleName } from "../concepts/coverChoice";
import type { Leaf } from "./leaves";
import { markShape } from "./marks";

/** "Gouache Storybook cover", "Pages 7–8", or what the ledger recorded when the leaf is gone. */
export function useMarkLabel(): (mark: Mark, leaf: Leaf | undefined) => string {
  const { t } = useTranslation();
  return (mark, leaf) => {
    const where = leaf
      ? (leaf.kind === "cover" ? t(strings.feedback.markCover, { style: leaf.name }) : t(strings.feedback.markPages, { pages: leaf.name }))
      : mark.type === "cover"
        ? t(strings.feedback.markCover, { style: coverStyleName(mark.cover ?? "") })
        : mark.page !== undefined
          ? t(strings.feedback.markPages, { pages: mark.page })
          : mark.spread !== undefined
            ? t(strings.feedback.markSpread, { spread: mark.spread })
            : mark.asset ?? "";
    const shape = markShape(mark);
    return shape === "whole" ? where : t(shape === "box" ? strings.feedback.markBoxOn : strings.feedback.markPinOn, { where });
  };
}
