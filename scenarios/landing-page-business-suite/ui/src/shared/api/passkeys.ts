import { createClient } from '@connectrpc/connect';
import { createScenarioConnectTransport } from '@vrooli/api-base';
import { PasskeyService, type Passkey } from '@vrooli/proto-types/landing-page-business-suite/v1/passkeys_pb';
import { CONNECT_API_BASE } from './common';
import { getBrowserBinding } from '../../surfaces/user-auth/lib/browserBinding';

const client = createClient(PasskeyService, createScenarioConnectTransport({ baseUrl: CONNECT_API_BASE }));
const options = (signal?: AbortSignal) => ({ signal, headers: { 'X-Lpbs-Browser-Binding': getBrowserBinding() } });

// Registration returns just the identity and label until the next list.
export type PasskeySummary = Pick<Passkey, 'id' | 'nickname'> & Partial<Pick<Passkey, 'createdAt' | 'lastUsedAt' | 'backupState'>>;
export const beginPasskeyRegistration = () => client.beginRegistration({}, options());
export const finishPasskeyRegistration = (credentialJson: string, ceremonyId: string, nickname = '') =>
  client.finishRegistration({ credentialJson, ceremonyId, nickname }, options());
export const beginPasskeyAuthentication = (context = '', signal?: AbortSignal) =>
  client.beginAuthentication({ context }, options(signal));
export const finishPasskeyAuthentication = (credentialJson: string, ceremonyId: string, context = '') =>
  client.finishAuthentication({ credentialJson, ceremonyId, context }, options());
export const listPasskeys = () => client.listPasskeys({}, options());
export const renamePasskey = (id: string, nickname: string) => client.renamePasskey({ id, nickname }, options());
export const revokePasskey = (id: string) => client.revokePasskey({ id }, options());
