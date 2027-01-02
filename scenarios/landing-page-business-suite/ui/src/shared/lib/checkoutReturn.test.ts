import { renderHook, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { apiPost } from '../api/common';
import { useCheckoutReturn } from './checkoutReturn';

vi.mock('../api/common', () => ({ apiPost: vi.fn() }));
const post = vi.mocked(apiPost);

describe('useCheckoutReturn', () => {
  beforeEach(() => { vi.resetAllMocks(); post.mockResolvedValue(undefined); });

  it('asks the server to look at the checkout the buyer came back from', async () => {
    const { result } = renderHook(() => useCheckoutReturn('cs_123'));
    await waitFor(() => { expect(result.current).toBe(true); });
    expect(post).toHaveBeenCalledWith('/checkout/confirm', { session_id: 'cs_123' });
  });

  it('asks nothing without a checkout ID, and stays quiet when the server fails', () => {
    renderHook(() => useCheckoutReturn(null));
    renderHook(() => useCheckoutReturn('{CHECKOUT_SESSION_ID}'));
    expect(post).not.toHaveBeenCalled();
    post.mockRejectedValue(new Error('down'));
    const { result } = renderHook(() => useCheckoutReturn('cs_123'));
    expect(result.current).toBe(false);
  });
});
