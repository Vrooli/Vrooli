import { memo, useCallback } from 'react'
import {
  MarkdownRenderer as RclMarkdownRenderer,
  type MarkdownRendererProps,
} from '@vrooli/react-component-library/markdown-renderer/0'
import { fetchLinkPreview } from '@/lib/api/metadata'

export const MarkdownRenderer = memo(function MarkdownRenderer(props: MarkdownRendererProps) {
  const resolveLinkPreview = useCallback(async (href: string) => {
    const preview = await fetchLinkPreview(href)
    return preview && { ...preview, siteName: preview.site_name }
  }, [])
  const onLinkClick = useCallback<NonNullable<MarkdownRendererProps['onLinkClick']>>(
    (href, event) => {
      props.onLinkClick?.(href, event)
      if (!event.defaultPrevented) {
        event.preventDefault()
        window.open(href, '_blank', 'noopener,noreferrer')
      }
    },
    [props.onLinkClick],
  )

  return (
    <RclMarkdownRenderer
      {...props}
      resolveLinkPreview={resolveLinkPreview}
      timeMentions={false}
      onLinkClick={onLinkClick}
    />
  )
})
