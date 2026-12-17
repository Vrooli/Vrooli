import type { MachineConnectClient } from '@vrooli/compute-ui';
import {
  applyMachinePermissions, decideMachinePairingRequest, fetchMachineConnect, forgetMachine,
  grantMachineMonitorAccess, issueMachinePairingCode, renameMachine,
} from './api';

export const machineConnectClient: MachineConnectClient = {
  load: signal => fetchMachineConnect(signal),
  issuePairingCode: input => issueMachinePairingCode(input),
  decideRequest: (id, input) => decideMachinePairingRequest(id, input),
  grantAccess: id => grantMachineMonitorAccess(id),
  rename: (id, name) => renameMachine(id, name),
  applyPermissions: (id, input) => applyMachinePermissions(id, input),
  forget: (id, confirmName) => forgetMachine(id, confirmName),
};
