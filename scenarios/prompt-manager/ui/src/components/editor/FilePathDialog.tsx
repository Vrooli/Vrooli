import { Button } from '@vrooli/react-component-library/Button/2'
import { Cluster } from '@vrooli/react-component-library/Cluster/1'
import { Input } from '@vrooli/react-component-library/Input/1'
import { OverlayActionBar } from '@vrooli/react-component-library/OverlayActionBar/1'
import { ResponsiveDialog } from '@vrooli/react-component-library/ResponsiveDialog/1'
import { Stack } from '@vrooli/react-component-library/Stack/1'
import { Text } from '@vrooli/react-component-library/Text/1'

interface FilePathDialogProps {
  owner: 'agent' | 'team'
  open: boolean
  mode: 'add' | 'rename'
  path: string
  recommendations: readonly string[]
  onChange: (path: string) => void
  onClose: () => void
  onConfirm: () => Promise<void>
}

export function FilePathDialog({ owner, open, mode, path, recommendations, onChange, onClose, onConfirm }: FilePathDialogProps) {
  const adding = mode === 'add'
  const field = owner + '-file-path'
  const valid = Boolean(path.trim())
  const confirm = () => { if (valid) void onConfirm() }

  return (
    <ResponsiveDialog
      open={open}
      onClose={onClose}
      title={adding ? 'Create New File' : 'Rename File'}
      closeLabel={owner === 'team' ? 'Close team file dialog' : 'Close file dialog'}
      dismissAffordance="close"
      size="sm"
      contentPadding="comfortable"
      testId={owner + '-file-dialog'}
      footer={<OverlayActionBar actions={[
        { id: 'confirm', primary: true, label: adding ? 'Create' : 'Rename', disabled: !valid, onSelect: confirm },
        { id: 'cancel', label: 'Cancel', onSelect: onClose },
      ]} />}
    >
      <Stack gap="md">
        {adding && recommendations.length > 0 && (
          <Stack gap="xs">
            <Text textStyle="label">Recommended Files</Text>
            <Cluster gap="xs">
              {recommendations.map(name => {
                const selected = path.trim().toLowerCase() === name.toLowerCase()
                return (
                  <Button key={name} type="button" size="sm" variant={selected ? 'secondary' : 'ghost'}
                    aria-pressed={selected} onClick={() => onChange(name)}>
                    {name}
                  </Button>
                )
              })}
            </Cluster>
          </Stack>
        )}
        <Stack gap="xs">
          <label htmlFor={field}>File path</label>
          <Input id={field} aria-describedby={field + '-hint'} value={path}
            onChange={event => onChange(event.target.value)}
            onKeyDown={event => {
              if (event.key !== 'Enter' || event.nativeEvent.isComposing) return
              event.preventDefault()
              confirm()
            }}
            placeholder="path/to/file.md" />
          <Text id={field + '-hint'} textStyle="caption">You can create folders by including slashes in the path.</Text>
        </Stack>
      </Stack>
    </ResponsiveDialog>
  )
}
