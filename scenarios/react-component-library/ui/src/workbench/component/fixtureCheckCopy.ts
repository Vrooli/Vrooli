import type { FixtureCheck } from "./fixtureChecks";
import { finite, text } from "./fixtureValue";

/** A catalog key paired with its English text, so the catalog sync can read it. */
export interface Phrase {
  key: string;
  fallback: string;
  values?: Record<string, unknown>;
}

export interface Copy {
  label: Phrase;
  detail: Phrase;
}

function count(value: Record<string, unknown>, field: string): number {
  return finite(value[field]) ?? 0;
}

/**
 * Copy for one check, chosen by its verdict. Each check has one way to be
 * not-applicable (no interactive element, no text, a fixture declared empty),
 * so the verdict names the reason; a check that never came back says so
 * instead, with the harness's own reason where it gives a useful one.
 */
export function copyFor(check: FixtureCheck): Copy {
  const { id, verdict, reason, value } = check;
  // A reason the harness names for a check that did not run; any other reads neutrally.
  const unreported =
    reason === "no-stage"
      ? {
          key: "workbench.component.fitDetailNoStage",
          fallback: "Nothing was rendered to measure.",
        }
      : {
          key: "workbench.component.fitDetailUnreported",
          fallback: "The preview harness did not report this check.",
        };
  // Not-applicable has one meaning per reason: only `renders-nothing` is a
  // fixture that declares itself empty; every other reason says what it is.
  const notApplicable: Phrase =
    reason === "renders-nothing"
      ? {
          key: "workbench.component.fitDetailRenderEmpty",
          fallback: "This fixture renders no visible content by design.",
        }
      : {
          key: "workbench.component.fitDetailNotApplicable",
          fallback: "This check does not apply to this fixture.",
        };
  switch (id) {
    case "context":
      return {
        label: {
          key: "workbench.component.fitLabelContext",
          fallback: "Only the component renders",
        },
        detail:
          verdict === "pass"
            ? {
                key: "workbench.component.fitDetailContextPass",
                fallback: "Nothing but the component is drawn.",
              }
            : verdict === "fail" && reason === "no-owned-root"
              ? {
                  key: "workbench.component.fitDetailContextNoOwnedRoot",
                  fallback:
                    "The fixture paints content, but none of it is this component's own. Declare that it renders nothing and paint nothing, or render the component itself.",
                }
              : verdict === "fail"
                ? {
                    key: "workbench.component.fitDetailContextFail",
                    fallback:
                      "{{text}} text and {{boxes}} boxes sit outside the component: “{{sample}}”",
                    values: {
                      text: count(value, "text"),
                      boxes: count(value, "boxes"),
                      sample: Array.isArray(value.sample)
                        ? value.sample.filter((entry) => typeof entry === "string").join(" · ")
                        : "",
                    },
                  }
                : verdict === "na"
                  ? reason === "renders-nothing"
                    ? notApplicable
                    : reason === "nothing-rendered"
                      ? {
                          key: "workbench.component.fitDetailContextNothingRendered",
                          fallback: "The fixture painted nothing, so there is nothing to check.",
                        }
                      : {
                          key: "workbench.component.fitDetailContextDirect",
                          fallback:
                            "The preview mounts this component itself, so nothing else is drawn around it.",
                        }
                  : unreported,
      };
    case "render":
      return {
        label: { key: "workbench.component.fitLabelRender", fallback: "Renders content" },
        detail:
          verdict === "fail" && reason === "not-rendered"
            ? {
                key: "workbench.component.fitDetailNotRendered",
                fallback: "The fixture failed to render.",
              }
            : verdict === "fail"
              ? {
                  key: "workbench.component.fitDetailRenderNothing",
                  fallback: "The fixture rendered nothing visible.",
                }
              : verdict === "na"
                ? notApplicable
                : unreported,
      };
    case "size": {
      const width = count(value, "width");
      const height = count(value, "height");
      return {
        label: { key: "workbench.component.fitLabelSize", fallback: "Renders at a usable size" },
        detail:
          verdict === "pass"
            ? {
                key: "workbench.component.fitDetailSize",
                fallback: "{{width}} × {{height}} px rendered.",
                values: { width, height },
              }
            : verdict === "fail"
              ? {
                  key: "workbench.component.fitDetailSizeEmpty",
                  fallback: "Rendered at {{width}} × {{height}} px, which has no usable area.",
                  values: { width, height },
                }
              : verdict === "na"
                ? notApplicable
                : unreported,
      };
    }
    case "touch": {
      // The minimum is the harness's; it is only named when the harness said it.
      const min = finite(value.threshold);
      return {
        label:
          min === undefined
            ? { key: "workbench.component.fitLabelTouchPlain", fallback: "Touch targets" }
            : {
                key: "workbench.component.fitLabelTouch",
                fallback: "Touch targets ≥ {{min}} px",
                values: { min },
              },
        detail:
          verdict === "na"
            ? {
                key: "workbench.component.fitDetailTouchNone",
                fallback: "No interactive elements.",
              }
            : verdict === "pass"
              ? {
                  key: "workbench.component.fitDetailTouchPass",
                  fallback: "All {{total}} interactive elements meet the minimum size.",
                  values: { total: count(value, "total") },
                }
              : verdict === "warn" || verdict === "fail"
                ? {
                    key: "workbench.component.fitDetailTouchSmall",
                    fallback:
                      "{{small}} of {{total}} interactive elements are under the minimum size.",
                    values: { small: count(value, "small"), total: count(value, "total") },
                  }
                : unreported,
      };
    }
    case "contrast": {
      const ratio = finite(value.ratio);
      const exempt = count(value, "exemptDisabled");
      const unresolved = count(value, "unresolved");
      return {
        label: { key: "workbench.component.fitLabelContrast", fallback: "Text contrast" },
        detail:
          verdict === "na"
            ? exempt > 0
              ? {
                  key: "workbench.component.fitDetailContrastInactive",
                  fallback: "Only inactive controls carry text, and those are exempt.",
                }
              : {
                  key: "workbench.component.fitDetailContrastNone",
                  fallback: "No readable text, so there is no contrast to measure.",
                }
            : ratio !== undefined && verdict !== "unmeasured"
              ? unresolved > 0
                ? {
                    key: "workbench.component.fitDetailContrastPartial",
                    fallback:
                      "{{ratio}}:1 · {{label}}. {{count}} more text samples sit over something unmeasurable and were skipped.",
                    values: {
                      ratio: ratio.toFixed(1),
                      label: text(value.label) ?? "",
                      count: unresolved,
                    },
                  }
                : {
                    key: "workbench.component.fitDetailContrast",
                    fallback: "{{ratio}}:1 · {{label}}",
                    values: { ratio: ratio.toFixed(1), label: text(value.label) ?? "" },
                  }
              : reason === "background-image"
                ? {
                    key: "workbench.component.fitDetailContrastImage",
                    fallback: "The text sits over an image, so its contrast cannot be computed.",
                  }
                : reason === "background-covered"
                  ? {
                      key: "workbench.component.fitDetailContrastCovered",
                      fallback: "Something sits between the text and its background.",
                    }
                  : reason === "text-not-solid"
                    ? {
                        key: "workbench.component.fitDetailContrastNotSolid",
                        fallback:
                          "The text is not a solid colour, so its contrast cannot be computed.",
                      }
                    : reason === "background-unresolved"
                      ? {
                          key: "workbench.component.fitDetailContrastBackground",
                          fallback: "The background behind the text could not be resolved.",
                        }
                      : unreported,
      };
    }
    case "clip":
      return {
        label: { key: "workbench.component.fitLabelClip", fallback: "Text is not clipped" },
        detail:
          verdict === "na"
            ? {
                key: "workbench.component.fitDetailClipNone",
                fallback: "No readable text.",
              }
            : verdict === "pass"
              ? {
                  key: "workbench.component.fitDetailClipPass",
                  fallback: "No visible text is cut off.",
                }
              : verdict === "fail"
                ? {
                    key: "workbench.component.fitDetailClipFail",
                    fallback: "Cut-off text ({{count}}): “{{sample}}”",
                    values: { count: count(value, "clipped"), sample: text(value.sample) ?? "" },
                  }
                : unreported,
      };
    case "words":
      return {
        label: { key: "workbench.component.fitLabelWords", fallback: "Words stay whole" },
        detail:
          verdict === "na"
            ? {
                key: "workbench.component.fitDetailWordsNone",
                fallback: "No readable text.",
              }
            : verdict === "pass"
              ? {
                  key: "workbench.component.fitDetailWordsPass",
                  fallback: "No word is split across lines.",
                }
              : verdict === "fail"
                ? {
                    key: "workbench.component.fitDetailWordsFail",
                    fallback: "{{count}} word(s) split across lines: “{{sample}}”",
                    values: { count: count(value, "split"), sample: text(value.sample) ?? "" },
                  }
                : unreported,
      };
    case "contain":
      return {
        label: { key: "workbench.component.fitLabelContain", fallback: "Stays inside its box" },
        detail:
          verdict === "pass"
            ? {
                key: "workbench.component.fitDetailContainPass",
                fallback: "Nothing spills outside the component box.",
              }
            : verdict === "fail" && count(value, "overflowX") === 0 && count(value, "viewportX") > 0
              ? {
                  key: "workbench.component.fitDetailContainViewport",
                  fallback: "Extends {{overflow}} px past the screen.",
                  values: { overflow: Math.round(count(value, "viewportX")) },
                }
              : verdict === "fail"
                ? {
                    key: "workbench.component.fitDetailContainFail",
                    fallback: "Content spills {{overflow}} px outside the component box.",
                    values: { overflow: Math.round(count(value, "overflowX")) },
                  }
                : verdict === "na"
                  ? notApplicable
                  : unreported,
      };
    default:
      // A check this build has no copy for: its id as the label, its verdict as
      // the signal, and a neutral line, so a new harness check is visible
      // immediately instead of silently missing.
      return {
        label: { key: "workbench.component.fitLabelOther", fallback: "{{id}}", values: { id } },
        detail:
          verdict === "pass" || verdict === "na"
            ? { key: "workbench.component.fitDetailOtherOk", fallback: "Nothing to flag." }
            : verdict === "unmeasured"
              ? unreported
              : {
                  key: "workbench.component.fitDetailOtherFlag",
                  fallback: "The harness flagged this check.",
                },
      };
  }
}
