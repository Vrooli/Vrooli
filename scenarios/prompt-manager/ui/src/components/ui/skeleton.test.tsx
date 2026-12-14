import { screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { Skeleton } from '@vrooli/react-component-library/Skeleton/1'
import { render as renderWithProviders } from '@/test-utils/renderWithProviders'

describe('released Skeleton contract', () => {
  it('keeps caller sizing while exposing an accessible loading status', () => {
    renderWithProviders(<Skeleton className="!min-h-0 !min-w-0 h-4 w-24" />)

    expect(screen.getByRole('status', { name: 'Loading' })).toHaveClass('!min-h-0', '!min-w-0', 'h-4', 'w-24')
  })
})
