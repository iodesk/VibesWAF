import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { AsyncSection } from './AsyncSection'

describe('AsyncSection', () => {
  it('keeps the section shell visible while loading', () => {
    render(
      <AsyncSection loading skeleton={<div>Traffic loading</div>}>
        <div>Traffic data</div>
      </AsyncSection>,
    )

    expect(screen.getByText('Traffic loading')).toBeInTheDocument()
    expect(screen.queryByText('Traffic data')).not.toBeInTheDocument()
  })

  it('shows an isolated retry state when only this section fails', () => {
    const retry = vi.fn()
    render(
      <AsyncSection error retry={retry}>
        <div>Traffic data</div>
      </AsyncSection>,
    )

    expect(screen.getByText('Unable to load this section')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(retry).toHaveBeenCalledOnce()
  })

  it('renders data without waiting for another section', () => {
    render(
      <AsyncSection>
        <div>Traffic data</div>
      </AsyncSection>,
    )

    expect(screen.getByText('Traffic data')).toBeInTheDocument()
  })
})
