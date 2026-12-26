import { useEffect, useMemo, useRef, useState } from "react";
import { PlanetScene } from "../picture/PlanetScene";
import type { PictureModel } from "../picture/picture";
import { productName } from "../../lib/product";
import "./walkthrough.css";

// Practice decisions only update this component. There is no vault client,
// real principal or request ID in the exercise.
export function Walkthrough({ plain, finish }: { plain: boolean; finish: () => void }) {
  const [step, setStep] = useState(0);
  const [npm, setNpm] = useState(true);
  const [allowed, setAllowed] = useState(false);
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    heading.current?.focus();
  }, [step]);
  const places = npm ? "GitHub and npm" : "GitHub only";
  const model = useMemo<PictureModel>(
    () => ({
      star: { doors: ["GitHub", "npm"].map((name) => ({ name, shape: "arched", rings: false })) },
      train: [],
      asking: [],
      planets:
        step === 0
          ? []
          : [
              {
                id: "practice",
                name: "Echo",
                where: "",
                kind: "planet",
                status: "named",
                asking: step < 3 ? 1 : 0,
                doors:
                  step === 3 && allowed
                    ? (npm ? ["GitHub", "npm"] : ["GitHub"]).map((name) => ({
                        name,
                        shape: "arched",
                        rings: false,
                      }))
                    : [],
              },
            ],
    }),
    [step, allowed, npm],
  );
  function decide(yes: boolean) {
    setAllowed(yes);
    setStep(3);
  }
  return (
    <section className="landing walkthrough" aria-label="Getting started">
      <div className="welcome">
        <div className="guide-top">
          <strong>Getting started</strong>
          <span>Step {step + 1} of 4</span>
        </div>
        <progress max={4} value={step + 1} aria-label="Walkthrough progress" />
        <h1 tabIndex={-1} ref={heading}>
          {
            [
              "Welcome to " + productName,
              "Meet Echo",
              "Choose what to allow",
              allowed ? "You let Echo in" : "You kept Echo out",
            ][step]
          }
        </h1>
        {step === 0 && (
          <p>
            Your logins live on the orange star. Each agent gets a planet. Bare planets have no agent yet.
          </p>
        )}
        {step === 1 && (
          <p>
            Echo is a fictional agent here to help you practice. It wants to sign in to GitHub and npm to
            draft release notes.
          </p>
        )}
        {step === 2 && (
          <>
            <p>
              Echo only needs GitHub to draft release notes. Try leaving npm out, or decline the whole
              request.
            </p>
            <div className="practice-scope">
              <strong>GitHub</strong>
              <span>For this job</span>
              <strong>{npm ? "npm" : "npm left out"}</strong>
              <button onClick={() => setNpm(!npm)}>{npm ? "Leave out" : "Undo"}</button>
            </div>
          </>
        )}
        {step === 3 && (
          <p>
            {allowed
              ? "You chose " +
                places +
                " for this job. A real approval lets an agent sign in. Check Agents to see what it can use."
              : "Echo got no access. You can check past decisions in Timeline."}
          </p>
        )}
        <p className="practice-note">Practice only · Your vault stays unchanged.</p>
        <div className="guide-actions">
          {step < 2 && (
            <button className="main-action" onClick={() => setStep(step + 1)}>
              {step ? "Review request" : "Start walkthrough"}
            </button>
          )}
          {step === 2 && (
            <>
              <button className="main-action" onClick={() => decide(true)}>
                Let in
              </button>
              <button onClick={() => decide(false)}>Keep out</button>
            </>
          )}
          {step === 3 && (
            <button className="main-action" onClick={finish}>
              Finish walkthrough
            </button>
          )}
          {step > 0 && <button onClick={() => setStep(step - 1)}>Back</button>}
          {step < 3 && <button onClick={finish}>Skip tour</button>}
        </div>
      </div>
      <div className="practice-sky" ref={(node) => node?.setAttribute("inert", "")} aria-hidden="true">
        <PlanetScene plain={plain} model={model} />
      </div>
    </section>
  );
}
