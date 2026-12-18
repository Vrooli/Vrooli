import { describe, expect, it } from 'vitest'
import layoutSource from './SkillManagerLayout.tsx?raw'

describe('SkillManagerLayout new-skill lifecycle', () => {
  it('keeps New Skill client-only until an explicit save', () => {
    const createHandler = layoutSource.match(
      /const handleCreateNew = useCallback\([\s\S]*?\n {2}}, \[isMobile, navigate\]\)/
    )?.[0]
    const saveHandler = layoutSource.match(
      /const handleSaveCurrentSkill = useCallback\([\s\S]*?\n {2}}, \[creatingSkillDraft, createSkill, formState, navigate, saveCurrentSkill, showSaveResultToast\]\)/
    )?.[0]

    expect(createHandler).toBeDefined()
    expect(createHandler).toContain("navigate(skillDetailPath('new'))")
    expect(createHandler).not.toContain('createSkill(')
    expect(layoutSource).toContain("content: '# New Skill\\n\\nEnter your skill content here...'")

    expect(saveHandler).toBeDefined()
    expect(saveHandler).toContain('if (creatingSkillDraft)')
    expect(saveHandler).toContain('await createSkill(')
    expect(saveHandler).toContain("movePromptState('new', created.id)")
    expect(saveHandler).toContain('markAsSaved(created.id, created)')
    expect(saveHandler).not.toContain("removePrompt('new')")
    expect(layoutSource).toContain('isDirty={isDirty || creatingSkillDraft}')
    expect(layoutSource).toContain('if ((isDirty || creatingSkillDraft) && validation.valid)')
  })

  it('delegates the mobile navigation frame to the released sidebar contract', () => {
    expect(layoutSource).toContain("import { SidebarShell } from '@vrooli/react-component-library/SidebarShell/2'")
    expect(layoutSource).toContain('<SidebarShell')
    expect(layoutSource).toContain('onMobileClose={() => setIsMobileSidebarOpen(false)}')
    expect(layoutSource).toContain('role="status"')
    expect(layoutSource).not.toMatch(/role="dialog"\s+aria-modal="true"\s+aria-label="Loading prompt manager data"/)
  })
})
