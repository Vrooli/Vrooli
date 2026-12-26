/** Serialize owner recovery while ensuring a changed auth context gets its own read. */
export class RecoveryGate<TIdentity> {
  private active?: { identity: TIdentity; promise: Promise<unknown> };

  get isRunning() {
    return this.active !== undefined;
  }

  run<Result>(identity: TIdentity, recover: () => Promise<Result>): Promise<Result> {
    const active = this.active;
    if (active) {
      if (active.identity === identity) return active.promise as Promise<Result>;
      return active.promise.then(
        () => this.run(identity, recover),
        () => this.run(identity, recover),
      );
    }

    const flight: { identity: TIdentity; promise: Promise<Result> } = {
      identity,
      promise: Promise.resolve().then(recover),
    };
    this.active = flight;
    flight.promise = flight.promise.finally(() => {
      if (this.active === flight) this.active = undefined;
    });
    return flight.promise;
  }
}
