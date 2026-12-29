import { fireEvent, screen } from "@testing-library/react";
import { renderWithProviders as render } from "../../../test-utils";
import { expect, it } from "vitest";
import { strings } from "../../../consts/strings";
import { projectKey, savedProjects } from "../../studio/useWritingSettings";
import { DICTIONARY_KEY, useDictationDictionary } from "../useDictationDictionary";
import { DictationDictionary } from "./DictationDictionary";

const labels = strings.dictationStudio;
function Example({ project = "" }: { project?: string }) {
  const dictionary = useDictationDictionary(projectKey(project, DICTIONARY_KEY));
  return <>
    <DictationDictionary dictionary={dictionary} disabled={false} download={() => {}} />
    <span data-testid="hints">{dictionary.prompt()}</span>
  </>;
}

it("prepares an exact pronunciation with no hints and keeps each project's saved list removable", () => {
  const view = render(<Example project="Team: Core" />);
  const form = (heard: string, preferred: string) => {
    fireEvent.change(screen.getByLabelText(labels.heard), { target: { value: heard } });
    fireEvent.change(screen.getByLabelText(labels.preferred), { target: { value: preferred } });
  };
  form("Vroo Lee", "Vrooli");
  fireEvent.click(screen.getByText(labels.addPronunciation));
  expect(screen.getByLabelText(labels.dictionaryHelp)).toHaveValue("Vroo Lee → Vrooli");
  expect(screen.getByTestId("hints")).toBeEmptyDOMElement();
  expect(savedProjects()).toEqual([]);
  fireEvent.click(screen.getByText(labels.dictionarySave));
  expect(savedProjects()).toEqual(["Team: Core"]);
  form("Vroo Lee", "Vruli");
  expect(screen.getByText(labels.addPronunciation).closest("button")).toBeDisabled();
  expect(screen.getByText(labels.pronunciationInvalid)).toBeInTheDocument();
  view.rerender(<Example />);
  expect(screen.getByLabelText(labels.heard)).toHaveValue("");
  expect(screen.getByLabelText(labels.dictionaryHelp)).toHaveValue("");
  fireEvent.change(screen.getByLabelText(labels.dictionaryHelp), { target: { value: "Other" } });
  fireEvent.click(screen.getByText(labels.dictionarySave));
  expect(screen.getByTestId("hints")).toHaveTextContent("Other.");
  view.rerender(<Example project="Team: Core" />);
  expect(screen.getByLabelText(labels.dictionaryHelp)).toHaveValue("Vroo Lee → Vrooli");
  expect(screen.getByTestId("hints")).toBeEmptyDOMElement();
  fireEvent.click(screen.getByText(labels.dictionaryClear));
  expect(savedProjects()).toEqual([]);
  view.rerender(<Example />);
  expect(screen.getByTestId("hints")).toHaveTextContent("Other.");
});

it("does not carry an unsaved term across empty storage scopes", () => {
  const view = render(<Example />);
  fireEvent.change(screen.getByLabelText(labels.dictionaryHelp), { target: { value: "Session" } });
  view.rerender(<Example project="Work" />);
  expect(screen.getByLabelText(labels.dictionaryHelp)).toHaveValue("");
  expect(screen.getByTestId("hints")).toBeEmptyDOMElement();
});
