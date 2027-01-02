import { createClient } from '@connectrpc/connect';
import type { Client, Transport } from '@connectrpc/connect';
import { AccountsService } from '@vrooli/proto-types/compute-manager/v1/accounts/accounts_pb';
import { ActivityService } from '@vrooli/proto-types/compute-manager/v1/activity/activity_pb';
import { ComputersService } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import { CostsService } from '@vrooli/proto-types/compute-manager/v1/costs/costs_pb';
import { RentalService } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import { WatchService } from '@vrooli/proto-types/compute-manager/v1/watch/watch_pb';
import { TaskService } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import { PairingService } from '@vrooli/proto-types/vrooli-bridge/v1/pairing/pairing_pb';
import type { OwnerDoor } from './door.js';
import { createDoor, throughDoor } from './door.js';
import { withoutUnserved } from './unserved.js';

export interface ComputeTransports {
  /** Reaches Compute Manager. */
  compute: Transport;
  /** Reaches System Monitor's tasks. The same transport when it is served at one address. */
  tasks: Transport;
  /** Reaches Bridge's pairing. The same transport when it is served at one address. */
  pairing: Transport;
  /** The owner's sign-in. The one at the page's own address when left out. */
  door?: OwnerDoor;
}

export interface ComputeClients {
  computers: Client<typeof ComputersService>;
  rental: Client<typeof RentalService>;
  watch: Client<typeof WatchService>;
  accounts: Client<typeof AccountsService>;
  costs: Client<typeof CostsService>;
  activity: Client<typeof ActivityService>;
  tasks: Client<typeof TaskService>;
  pairing: Client<typeof PairingService>;
  door: OwnerDoor;
}

export function createComputeClients({ door = createDoor(), ...transports }: ComputeTransports): ComputeClients {
  const compute = throughDoor(withoutUnserved(transports.compute), door);
  const tasks = throughDoor(withoutUnserved(transports.tasks), door);
  const pairing = throughDoor(withoutUnserved(transports.pairing), door);
  return {
    computers: createClient(ComputersService, compute),
    rental: createClient(RentalService, compute),
    watch: createClient(WatchService, compute),
    accounts: createClient(AccountsService, compute),
    costs: createClient(CostsService, compute),
    activity: createClient(ActivityService, compute),
    tasks: createClient(TaskService, tasks),
    pairing: createClient(PairingService, pairing),
    door,
  };
}
