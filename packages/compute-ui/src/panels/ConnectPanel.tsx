import { useQuery } from '@tanstack/react-query';
import type { PairingRequest } from '@vrooli/proto-types/vrooli-bridge/v1/pairing/pairing_pb';
import { ExternalLink } from 'lucide-react';
import { useState } from 'react';
import { explain, useProblem } from '../apply.js';
import { useCompute } from '../context.js';
import { toDate } from '../format.js';
import { Panel } from '../panel.js';
import { Button, HardwarePicture, Note, Spinner, Switch, TextButton } from '../primitives.js';
import { useComputers, useRefresh } from '../queries.js';

/** The picture that suits what a joining computer says about itself. */
const pictureFor = (request: PairingRequest): string =>
  request.os.toLowerCase().includes('darwin') || request.os.toLowerCase().includes('mac') ? 'mini' : 'tower';

/**
 * Adds a computer the person already has. They only compare three words, which
 * come from the key the other computer made for itself.
 */
export function ConnectPanel() {
  const { clients, f, w, clock, close, go, say } = useCompute();
  const joinUrl = useComputers().data?.joinUrl ?? '';
  const refresh = useRefresh();
  const [seenId, setSeenId] = useState('');
  const [refused, setRefused] = useState(false);
  const [canRun, setCanRun] = useState(true);
  const [answering, setAnswering] = useState(false);
  // Whether it is a computer that was here before. Only a person can say so.
  const [again, setAgain] = useState<boolean>();
  const [problem, setProblem] = useProblem();

  const code = useQuery({
    queryKey: ['compute', 'join-code'],
    queryFn: ({ signal }) => clients.pairing.issuePairingCode({ short: true }, { signal }),
    // One code for one opening of this panel. A new one is asked for on purpose.
    staleTime: Infinity,
    gcTime: 0,
    refetchOnWindowFocus: false,
    retry: false,
  });
  const requests = useQuery({
    queryKey: ['compute', 'join-requests'],
    queryFn: ({ signal }) => clients.pairing.listPairingRequests({}, { signal }),
    refetchInterval: refused ? false : 2000,
    gcTime: 0,
  });
  const waiting = requests.data?.requests ?? [];
  const request = waiting.find(r => r.id === seenId) ?? waiting[0];
  const expires = code.data?.expiresAt && toDate(code.data.expiresAt);
  const expired = expires !== undefined && expires <= clock();

  // The first preset only looks, the last one may do everything. A person's own computers get that by joining.
  const presets = requests.data?.presets ?? [];
  const preset = canRun ? presets.at(-1) : presets[0];

  const before = request?.looksLikeNodeId ? request.looksLikeNodeName : '';

  const answer = async (approve: boolean) => {
    if (!request || answering) return;
    setAnswering(true);
    setProblem('');
    try {
      await clients.pairing.approvePairing({
        requestId: request.id, approve, scopes: approve ? preset?.scopes ?? [] : [], confirmationWords: approve ? request.confirmationWords : [],
        sameComputerAsNodeId: approve && again ? request.looksLikeNodeId : '',
      });
      if (!approve) {
        setRefused(true);
        return;
      }
      await refresh();
      close();
      say(again && before ? w.connect.isBack(before) : w.connect.connected(request.name));
    } catch (error) {
      setProblem(explain(error, w));
    } finally {
      setAnswering(false);
    }
  };

  if (refused) {
    return (
      <Panel title={w.connect.title} footer={<Button onClick={close}>{w.common.close}</Button>}>
        <div role="status"><p className="vc-big">{w.connect.nothingAdded}</p><p>{w.connect.didntMatch}</p></div>
      </Panel>
    );
  }
  if (request) {
    return (
      <Panel
        title={w.connect.title}
        footer={(
          <>
            {problem && <div role="alert"><Note hot>{problem}</Note></div>}
            <div className="vc-two">
              <Button disabled={answering} onClick={() => { void answer(false); }}>{w.connect.no}</Button>
              <Button look="go" busy={answering} disabled={before !== '' && again === undefined} onClick={() => { setSeenId(request.id); void answer(true); }}>{w.connect.yes}</Button>
            </div>
          </>
        )}
      >
        <HardwarePicture kind={pictureFor(request)} className="vc-found" />
        <div role="status">
          <p className="vc-big">{request.name}</p>
          <p>{w.connect.sameWords}</p>
          <p className="vc-words">{request.confirmationWords.map(word => <b key={word}>{word}</b>)}</p>
        </div>
        {before && (
          <div className="vc-opts vc-again" role="group" aria-label={w.connect.beenHere}>
            <h3>{w.connect.beenHere}</h3>
            <button type="button" className="vc-opt vc-plain" aria-pressed={again === true} onClick={() => { setAgain(true); }}>
              <span><b>{w.connect.same(before)}</b><small>{w.connect.sameNote}</small></span>
            </button>
            <button type="button" className="vc-opt vc-plain" aria-pressed={again === false} onClick={() => { setAgain(false); }}>
              <span><b>{w.connect.another}</b><small>{w.connect.anotherNote(before)}</small></span>
            </button>
          </div>
        )}
        {presets.length > 1 && <Switch label={w.connect.canRun} note={w.connect.canRunNote} on={canRun} onChange={setCanRun} />}
      </Panel>
    );
  }
  return (
    <Panel title={w.connect.title} footer={<Button onClick={close}>{w.common.cancel}</Button>}>
      <ol className="vc-join">
        <li><b>{w.connect.install}</b><span>{w.connect.installNote}</span></li>
        <li><b>{w.connect.choose}</b><span>{w.connect.chooseNote}</span></li>
        <li>
          <b>{w.connect.code}</b>
          {code.data && !expired && <span className="vc-code">{code.data.code}</span>}
          {code.data && !expired && expires && <span>{w.connect.codeUntil(f.when(expires))}</span>}
          {code.isError && <span role="alert">{w.connect.noCode}</span>}
          {(code.isError || expired) && <TextButton onClick={() => { void code.refetch(); }}>{w.connect.newCode}</TextButton>}
        </li>
      </ol>
      {requests.isError ? <div role="alert"><Note hot>{w.connect.unavailable}</Note></div> : <Spinner>{w.connect.waiting}</Spinner>}
      {joinUrl && <TextButton icon={ExternalLink} onClick={() => { go({ to: 'url', href: joinUrl }); }}>{w.connect.server}</TextButton>}
    </Panel>
  );
}
