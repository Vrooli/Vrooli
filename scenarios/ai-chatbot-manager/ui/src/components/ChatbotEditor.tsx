import { ChangeEvent, FormEvent, useEffect, useMemo, useState } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { Button } from '@vrooli/react-component-library/Button/2';
import { AlertDialog } from '@vrooli/react-component-library/AlertDialog/2';
import { Input } from '@vrooli/react-component-library/Input/1';
import {
  ArrowLeft,
  Cpu,
  Loader2,
  Palette,
  PenSquare,
  Rocket,
  Wand2,
} from 'lucide-react';

import apiClient from '../utils/api';
import type { Chatbot, ModelConfig, WidgetConfig } from '../types';
import { Textarea as RclTextarea } from "@vrooli/react-component-library/Textarea/1";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { Select as RclSelect } from "@vrooli/react-component-library/Select/1";

interface ChatbotForm {
  name: string;
  description: string;
  personality: string;
  knowledge_base: string;
  model_config: ModelConfig;
  widget_config: WidgetConfig & { greeting?: string };
}

const DEFAULT_FORM: ChatbotForm = {
  name: '',
  description: '',
  personality: 'You are a helpful assistant who responds with confidence and empathy.',
  knowledge_base: '',
  model_config: {
    model: 'chat.default',
    temperature: 0.7,
    max_tokens: 1000,
  },
  widget_config: {
    theme: 'light',
    position: 'bottom-right',
    primaryColor: '#2563eb',
    greeting: 'Hi! How can I help you today?',
  },
};

function ChatbotEditor() {
  const { id } = useParams();
  const navigate = useNavigate();
  const isEditing = Boolean(id);

  const [formData, setFormData] = useState<ChatbotForm>(DEFAULT_FORM);
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [feedback, setFeedback] = useState('');
  const [embedSnippet, setEmbedSnippet] = useState('');
  const [copyDialogError, setCopyDialogError] = useState('');

  useEffect(() => {
    let isMounted = true;

    const loadChatbot = async () => {
      if (!isEditing || !id) return;

      try {
        setLoading(true);
        const response = await apiClient.get(`/api/v1/chatbots/${id}`);
        if (!response.ok) {
          setFeedback('Unable to load chatbot details.');
          return;
        }

        const chatbot = (await response.json()) as Chatbot;
        if (!isMounted) return;

        setFormData({
          name: chatbot.name || DEFAULT_FORM.name,
          description: chatbot.description || DEFAULT_FORM.description,
          personality: chatbot.personality || DEFAULT_FORM.personality,
          knowledge_base: chatbot.knowledge_base || DEFAULT_FORM.knowledge_base,
          model_config: {
            model: (chatbot.model_config?.model as string) || 'chat.default',
            temperature: (chatbot.model_config?.temperature as number) ?? 0.7,
            max_tokens: (chatbot.model_config?.max_tokens as number) ?? 1000,
          },
          widget_config: {
            theme: (chatbot.widget_config?.theme as string) || 'light',
            position: (chatbot.widget_config?.position as string) || 'bottom-right',
            primaryColor: (chatbot.widget_config?.primaryColor as string) || '#2563eb',
            greeting: (chatbot.widget_config?.greeting as string) || DEFAULT_FORM.widget_config?.greeting,
          },
        });
      } catch (error) {
        console.error('Failed to load chatbot:', error);
        setFeedback('Unable to load chatbot details.');
      } finally {
        if (isMounted) {
          setLoading(false);
        }
      }
    };

    loadChatbot();
    return () => {
      isMounted = false;
    };
  }, [id, isEditing, navigate]);

  const handleFieldChange = (field: keyof ChatbotForm) => (event: ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) => {
    const value = event.target.value;
    setFormData((prev) => ({
      ...prev,
      [field]: value,
    }));
  };

  const handleModelConfigChange = (field: keyof ModelConfig) => (event: ChangeEvent<HTMLInputElement | HTMLSelectElement> | string) => {
    const value = typeof event === 'string' ? event : event.target.type === 'number' ? Number(event.target.value) : event.target.value;
    setFormData((prev) => ({
      ...prev,
      model_config: {
        ...prev.model_config,
        [field]: value,
      },
    }));
  };

  const handleWidgetConfigChange = (field: keyof (WidgetConfig & { greeting?: string })) => (
    event: ChangeEvent<HTMLInputElement | HTMLSelectElement> | string
  ) => {
    const value = typeof event === 'string' ? event : event.target.value;
    setFormData((prev) => ({
      ...prev,
      widget_config: {
        ...prev.widget_config,
        [field]: value,
      },
    }));
  };

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();

    if (!formData.name.trim()) {
      setFeedback('Please provide a descriptive name for this chatbot.');
      return;
    }

    try {
      setSaving(true);
      const response = isEditing && id
        ? await apiClient.put(`/api/v1/chatbots/${id}`, formData)
        : await apiClient.post('/api/v1/chatbots', formData);

      if (!response.ok) {
        setFeedback('Something went wrong while saving.');
        return;
      }

      const payload = (await response.json()) as { chatbot?: Chatbot; id?: string };
      const chatbotId = id || payload?.chatbot?.id || payload?.id;

      if (!isEditing && chatbotId) {
        setEmbedSnippet(`<script src="${window.location.origin}/widget.js" data-chatbot-id="${chatbotId}"></script>`);
        return;
      }

      navigate('/chatbots');
    } catch (error) {
      console.error('Failed to save chatbot:', error);
      setFeedback('Unable to save chatbot. Please try again.');
    } finally {
      setSaving(false);
    }
  };

  const copyEmbedAndContinue = async () => {
    try {
      await navigator.clipboard.writeText(embedSnippet);
      navigate('/chatbots');
    } catch {
      setCopyDialogError('Unable to copy automatically. Copy the snippet below manually.');
    }
  };

  const heading = useMemo(
    () =>
      isEditing
        ? { title: 'Refine chatbot experience', subtitle: 'Adjust tone, logic, and widget presentation in minutes.' }
        : { title: 'Launch a new chatbot', subtitle: 'Craft a high-converting assistant tailored to your brand.' },
    [isEditing]
  );

  if (loading) {
    return (
      <div className="card loading-card">
        <div className="loading-spinner" />
        <p>Loading chatbot configuration…</p>
      </div>
    );
  }

  return (
    <div className="page-stack">
      <header className="page-header">
        <Button className="ghost-button" variant="secondary" onClick={() => navigate('/chatbots')}>
          <ArrowLeft size={16} />
          <span>Back to chatbots</span>
        </Button>
        <div>
          <h2>{heading.title}</h2>
          <p>{heading.subtitle}</p>
        </div>
      </header>

      {feedback && <p role="alert">{feedback}</p>}

      <form className="editor-form" onSubmit={handleSubmit}>
        <section className="form-card">
          <header>
            <div>
              <h3>
                <PenSquare size={18} /> Identity & position
              </h3>
              <p>Define the persona, promise, and strategic positioning of this assistant.</p>
            </div>
          </header>
          <div className="form-grid">
            <div className="form-control">
              <label htmlFor="chatbot-name">Chatbot name *</label>
              <RclInput
                id="chatbot-name"
                type="text"
                value={formData.name}
                onChange={handleFieldChange('name')}
                placeholder="e.g. Enterprise Success Concierge"
                required
              />
              <span className="form-hint">Appears in analytics and internal dashboards.</span>
            </div>
            <div className="form-control">
              <label htmlFor="chatbot-description">Description</label>
              <RclInput
                id="chatbot-description"
                type="text"
                value={formData.description}
                onChange={handleFieldChange('description')}
                placeholder="High-touch onboarding companion for enterprise clients"
              />
              <span className="form-hint">Short summary to help your team remember the goal for this bot.</span>
            </div>
            <div className="form-control full">
              <label htmlFor="chatbot-personality">Personality & instructions *</label>
              <RclTextarea
                id="chatbot-personality"
                value={formData.personality}
                onChange={handleFieldChange('personality')}
                rows={6}
                required
              />
              <span className="form-hint">Outline tone, guardrails, escalation rules, and value proposition.</span>
            </div>
            <div className="form-control full">
              <label htmlFor="chatbot-knowledge">Knowledge base</label>
              <RclTextarea
                id="chatbot-knowledge"
                value={formData.knowledge_base}
                onChange={handleFieldChange('knowledge_base')}
                rows={6}
                placeholder="Key products, SLAs, pricing objections, integration requirements…"
              />
              <span className="form-hint">Provide structured context the chatbot can reference when answering questions.</span>
            </div>
          </div>
        </section>

        <section className="form-card">
          <header>
            <div>
              <h3>
                <Cpu size={18} /> AI configuration
              </h3>
              <p>Align generative behavior with business outcomes and compliance policies.</p>
            </div>
          </header>
          <div className="form-grid">
            <div className="form-control">
              <label htmlFor="model-select">Model Role</label>
              <RclSelect options={[{ value: "chat.default", label: "chat.default" }, { value: "chat.small", label: "chat.small" }]} id="model-select" value={formData.model_config?.model as string} onValueChange={handleModelConfigChange('model')}></RclSelect>
            </div>
            <div className="form-control">
              <label htmlFor="temperature">Temperature</label>
              <RclInput
                id="temperature"
                type="number"
                min={0}
                max={1}
                step={0.1}
                value={formData.model_config?.temperature ?? 0.7}
                onChange={handleModelConfigChange('temperature')}
              />
              <span className="form-hint">Controls creativity (0 = precise, 1 = imaginative).</span>
            </div>
            <div className="form-control">
              <label htmlFor="tokens">Max tokens</label>
              <RclInput
                id="tokens"
                type="number"
                min={100}
                max={4000}
                step={100}
                value={formData.model_config?.max_tokens ?? 1000}
                onChange={handleModelConfigChange('max_tokens')}
              />
              <span className="form-hint">Set the maximum response length for each answer.</span>
            </div>
          </div>
        </section>

        <section className="form-card">
          <header>
            <div>
              <h3>
                <Palette size={18} /> Widget experience
              </h3>
              <p>Tailor the on-site assistant to match brand guidelines and placement.</p>
            </div>
          </header>
          <div className="form-grid">
            <div className="form-control">
              <label htmlFor="widget-theme">Theme</label>
              <RclSelect options={[{ value: "light", label: "Light" }, { value: "dark", label: "Dark" }, { value: "professional", label: "Professional" }, { value: "modern", label: "Modern" }]} id="widget-theme" value={formData.widget_config?.theme as string} onValueChange={handleWidgetConfigChange('theme')}></RclSelect>
            </div>
            <div className="form-control">
              <label htmlFor="widget-position">Position</label>
              <RclSelect options={[{ value: "bottom-right", label: "Bottom right" }, { value: "bottom-left", label: "Bottom left" }, { value: "center", label: "Center" }]} id="widget-position" value={formData.widget_config?.position as string} onValueChange={handleWidgetConfigChange('position')}></RclSelect>
            </div>
            <div className="form-control">
              <label htmlFor="primary-color">Primary color</label>
              <RclInput
                id="primary-color"
                type="color"
                value={(formData.widget_config?.primaryColor as string) || '#2563eb'}
                onChange={handleWidgetConfigChange('primaryColor')}
              />
            </div>
            <div className="form-control full">
              <label htmlFor="widget-greeting">Greeting message</label>
              <RclInput
                id="widget-greeting"
                type="text"
                value={formData.widget_config?.greeting as string}
                onChange={handleWidgetConfigChange('greeting')}
                placeholder="Hi! How can I help you today?"
              />
              <span className="form-hint">Displayed as soon as a visitor opens the widget.</span>
            </div>
          </div>
        </section>

        <footer className="form-footer">
          <Button type="button" className="ghost-button" variant="secondary" onClick={() => navigate('/chatbots')} disabled={saving}>
            <Rocket size={16} />
            <span>Cancel</span>
          </Button>
          <Button type="submit" className="primary-action" variant="primary" disabled={saving}>
            {saving ? (
              <>
                <Loader2 size={16} className="spin" />
                <span>{isEditing ? 'Saving changes' : 'Create chatbot'}</span>
              </>
            ) : (
              <>
                <Wand2 size={16} />
                <span>{isEditing ? 'Save changes' : 'Create chatbot'}</span>
              </>
            )}
          </Button>
        </footer>
      </form>
      <AlertDialog
        open={Boolean(embedSnippet)}
        title="Chatbot created"
        description="Copy this embed snippet to deploy your chatbot, or skip and return to the chatbot list."
        status={copyDialogError ? 'error' : 'default'}
        errorMessage={copyDialogError}
        confirmLabel="Copy snippet"
        cancelLabel="Skip"
        onConfirm={copyEmbedAndContinue}
        onCancel={() => navigate('/chatbots')}
      >
        <label htmlFor="chatbot-embed-snippet">Embed snippet</label>
        <Input id="chatbot-embed-snippet" value={embedSnippet} readOnly />
      </AlertDialog>
    </div>
  );
}

export default ChatbotEditor;
