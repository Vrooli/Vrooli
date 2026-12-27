import { useQuery, useQueryClient } from "@tanstack/react-query";
import type { ComputerCard } from "@vrooli/proto-types/vrooli-onboarding/v1/computers/computers_pb";
import { useState } from "react";
import { useApi } from "../api/context";
import { t } from "../i18n";
import { isAsleep } from "../lib/computers";
import { refusal } from "./useChange";
import { useNotice } from "./useNotice";

const QUESTIONS = "questions";

/** What setup on that computer waits for. One without a house, or asleep, cannot be asked. */
export function useQuestions(card: ComputerCard) {
  const { questions } = useApi();
  const { target } = card;
  return useQuery({ queryKey: [QUESTIONS, target], queryFn: ({ signal }) => questions.open(target, { signal }), enabled: card.hasHouse && !isAsleep(card) });
}

/** Gives one answer. It is not a mutation of the query library, because that would keep what was sent. */
export function useAnswer(target: string) {
  const { questions } = useApi();
  const client = useQueryClient();
  const say = useNotice();
  const [busy, setBusy] = useState(false);
  const [wrong, setWrong] = useState("");
  const answer = async (id: string, value: string): Promise<void> => {
    setBusy(true);
    setWrong("");
    try {
      const why = await questions.answer(target, id, value);
      if (why) {
        setWrong(why);
        return;
      }
      say({ text: t("questions.done") });
      // Keys that open change what every other page says.
      await client.invalidateQueries();
    } catch (error) {
      say(refusal(error));
    } finally {
      setBusy(false);
    }
  };
  return { busy, wrong, answer };
}
