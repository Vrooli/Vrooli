import {componentRegion, previewModule} from '../../../../../packages/ux-feature-audit-tools/component-region.mjs'
import {fileURLToPath} from 'node:url'

export function archiveReader(entry) {
  return componentRegion({
    consumer: fileURLToPath(new URL('../../src/components/ArchiveDrawer.tsx', import.meta.url)),
    component: 'MessagesPane', from: './MessagesPane', exported: 'default', entry,
    required: ['sessionId', 'focusEventId', 'focusSequence', 'onSendToComposer'],
    enabled: ['readOnly'],
  })
}

export function archiveReaderPreview(entry) {
  return previewModule(archiveReader(entry), entry, fileURLToPath(new URL('./archive-reader.sample.js', import.meta.url)))
}
