import { FormContent, FormField } from '../../../types'
import { Plus, Trash2 } from 'lucide-react'
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { Select as RclSelect } from "@vrooli/react-component-library/Select/1";
import { Checkbox as RclCheckbox } from "@vrooli/react-component-library/Checkbox/1";


interface FormEditorProps {
  content: FormContent
  onChange: (content: FormContent) => void
}

const fieldTypes = [
  { value: 'text', label: 'Text' },
  { value: 'email', label: 'Email' },
  { value: 'tel', label: 'Phone' },
  { value: 'number', label: 'Number' },
  { value: 'textarea', label: 'Text Area' },
  { value: 'select', label: 'Dropdown' },
  { value: 'checkbox', label: 'Checkbox' },
]

const FormEditor = ({ content, onChange }: FormEditorProps) => {
  const handleFieldChange = (index: number, updates: Partial<FormField>) => {
    const newFields = [...(content.fields || [])]
    newFields[index] = { ...newFields[index], ...updates }
    onChange({ ...content, fields: newFields })
  }

  const addField = () => {
    const newField: FormField = {
      id: `field-${Date.now()}`,
      type: 'text',
      label: 'New Field',
      required: false
    }
    onChange({ ...content, fields: [...(content.fields || []), newField] })
  }

  const removeField = (index: number) => {
    const newFields = content.fields?.filter((_, i) => i !== index) || []
    onChange({ ...content, fields: newFields })
  }

  return (
    <div>
      <h3 className="text-lg font-semibold text-gray-900 mb-4">Form Fields</h3>

      <div className="space-y-4 mb-6">
        {content.fields?.map((field, index) => (
          <div key={field.id} className="p-4 bg-gray-50 rounded-lg">
            <div className="flex justify-between items-start mb-3">
              <div className="flex-1 grid grid-cols-2 gap-3">
                <div>
                  <label className="block text-xs font-medium text-gray-600 mb-1">
                    Label
                  </label>
                  <RclInput
                    type="text"
                    value={field.label}
                    onChange={(e) => handleFieldChange(index, { label: e.target.value })}
                    className="input w-full text-sm"
                    placeholder="Field label"
                  />
                </div>
                <div>
                  <label className="block text-xs font-medium text-gray-600 mb-1">
                    Type
                  </label>
                  <RclSelect options={[...fieldTypes.map((type) => ({ value: String(type.value), label: String(type.label) }))]}
                    value={field.type}
                    onValueChange={(selectedValue) => handleFieldChange(index, { type: selectedValue as FormField['type'] })}
                    className="input w-full text-sm"
                  ></RclSelect>
                </div>
              </div>
              <RclButton type="submit"
                onClick={() => removeField(index)}
                className="ml-3 p-1.5 hover:bg-red-50 rounded transition-colors"
              >
                <Trash2 className="w-4 h-4 text-red-500" />
              </RclButton>
            </div>

            <div className="grid grid-cols-2 gap-3">
              <div>
                <label className="block text-xs font-medium text-gray-600 mb-1">
                  Placeholder
                </label>
                <RclInput
                  type="text"
                  value={field.placeholder || ''}
                  onChange={(e) => handleFieldChange(index, { placeholder: e.target.value })}
                  className="input w-full text-sm"
                  placeholder="Placeholder text"
                />
              </div>
              <div className="flex items-end">
                <RclCheckbox className="flex items-center gap-2" label={<><span className="text-sm text-gray-700">Required</span></>} checked={field.required || false} onChange={(e) => handleFieldChange(index, { required: e.target.checked })} />
              </div>
            </div>

            {field.type === 'select' && (
              <div className="mt-3">
                <label className="block text-xs font-medium text-gray-600 mb-1">
                  Options (comma-separated)
                </label>
                <RclInput
                  type="text"
                  value={field.options?.join(', ') || ''}
                  onChange={(e) => handleFieldChange(index, { 
                    options: e.target.value.split(',').map(o => o.trim()).filter(Boolean)
                  })}
                  className="input w-full text-sm"
                  placeholder="Option 1, Option 2, Option 3"
                />
              </div>
            )}
          </div>
        ))}
      </div>

      <RclButton type="submit"
        onClick={addField}
        className="btn btn-secondary w-full"
      >
        <Plus className="w-4 h-4 mr-2" />
        Add Field
      </RclButton>

      <div className="mt-6">
        <label className="block text-sm font-medium text-gray-700 mb-2">
          Submit Button Text
        </label>
        <RclInput
          type="text"
          value={content.submitText || 'Submit'}
          onChange={(e) => onChange({ ...content, submitText: e.target.value })}
          className="input w-full"
          placeholder="Submit button text"
        />
      </div>
    </div>
  )
}

export default FormEditor