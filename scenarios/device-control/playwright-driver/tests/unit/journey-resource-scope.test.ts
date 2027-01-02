import { JourneyResourceScope } from '../journeys/support';

describe('JourneyResourceScope', () => {
  it('attempts every cleanup in reverse order and reports every failure', async () => {
    const scope = new JourneyResourceScope();
    const attempted: string[] = [];
    scope.add('first resource', () => {
      attempted.push('first');
      return Promise.reject(new Error('first failed'));
    });
    scope.add('second resource', () => {
      attempted.push('second');
      return Promise.reject(new Error('second failed'));
    });
    scope.add('third resource', () => {
      attempted.push('third');
      return Promise.resolve();
    });

    let failure: unknown;
    try {
      await scope.run(() => Promise.resolve('body result'));
    } catch (error) {
      failure = error;
    }

    expect(attempted).toEqual(['third', 'second', 'first']);
    expect(failure).toBeInstanceOf(AggregateError);
    expect((failure as AggregateError).errors).toHaveLength(2);
    expect((failure as AggregateError).errors.map((error: Error) => error.message)).toEqual([
      'Could not second resource',
      'Could not first resource',
    ]);
  });

  it('keeps a behavioral failure visible alongside cleanup failures', async () => {
    const scope = new JourneyResourceScope();
    const bodyFailure = new Error('behavior assertion failed');
    const cleanupFailure = new Error('cleanup failed');
    scope.add('recording session', () => {
      return Promise.reject(cleanupFailure);
    });

    let failure: unknown;
    try {
      await scope.run(() => {
        return Promise.reject(bodyFailure);
      });
    } catch (error) {
      failure = error;
    }

    expect(failure).toBeInstanceOf(AggregateError);
    expect((failure as AggregateError).errors).toEqual([
      bodyFailure,
      expect.objectContaining({ message: 'Could not recording session', cause: cleanupFailure }),
    ]);
  });
});
