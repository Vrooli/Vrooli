import { ActionType, networkMockOperationToString } from '../proto';
import type { HandlerContext, HandlerInstruction, HandlerResult, InstructionHandler } from './base';
import { NetworkRuleError } from '../session/network-mocks';

/** A receipt describes the effect, never a private pattern, URL, header or body. */
export class NetworkHandler implements InstructionHandler {
  getSupportedTypes(): string[] {
    return ['network-mock'];
  }

  async execute(
    { action }: HandlerInstruction,
    context: Pick<HandlerContext, 'page' | 'networkMocks' | 'workspace' | 'electronTarget'>
  ): Promise<HandlerResult> {
    if (action?.type !== ActionType.NETWORK_MOCK || action.params.case !== 'networkMock') {
      return {
        success: false,
        error: {
          code: 'INVALID_OPERATION',
          kind: 'user',
          retryable: false,
          message: 'A typed network operation is required.',
        },
      };
    }
    const owner = context.networkMocks;
    if (!owner || context.workspace || context.electronTarget) {
      return {
        success: false,
        error: {
          code: 'BROWSER_PERMISSION_DENIED',
          kind: 'auth',
          retryable: false,
          message: 'Network interception requires an isolated workflow browser.',
        },
      };
    }
    const params = action.params.value;
    try {
      const result = await owner.apply(context.page, params);
      const operation = networkMockOperationToString(params.operation);
      return { success: true, extracted_data: { network: { operation, ...result } } };
    } catch (error) {
      if (error instanceof NetworkRuleError) {
        return {
          success: false,
          error: {
            code: 'INVALID_OPERATION',
            kind: 'user',
            retryable: false,
            message: error.message,
          },
        };
      }
      return {
        success: false,
        error: {
          code: 'NETWORK_OPERATION_FAILED',
          kind: 'infra',
          retryable: false,
          message: 'The browser could not update its network rules.',
        },
      };
    }
  }
}
