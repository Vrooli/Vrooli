import { render, screen } from '@testing-library/react'
import { it, expect } from 'vitest'
import { AgentOutput } from './AgentOutput'

it('renders reports without loading remote images, enabling raw HTML or navigating to local paths', () => {
  const {container} = render(<AgentOutput text={'## Findings\n\n**Ready**\n\n![plot](https://example.com/plot) <img src="/tracking"> [local](/private) [script](javascript:alert) [reference](https://example.com)'} />)
  expect(screen.getByRole('heading',{name:'Findings'})).toBeVisible()
  expect(container.querySelector('strong')).toHaveTextContent('Ready')
  expect(container.querySelector('img')).toBeNull()
  expect(screen.getAllByRole('link')).toHaveLength(1)
  expect(screen.getByRole('link',{name:'reference'})).toHaveAttribute('rel','noopener noreferrer')
})
