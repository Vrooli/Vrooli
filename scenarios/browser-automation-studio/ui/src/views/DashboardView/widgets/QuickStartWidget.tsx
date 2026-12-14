import React, { useState } from 'react';

interface QuickStartWidgetProps {
  onAIGenerate: (prompt: string) => void;
  onCreateManual: () => void;
  isGenerating?: boolean;
}

export const QuickStartWidget: React.FC<QuickStartWidgetProps> = ({
  onAIGenerate,
  onCreateManual,
  isGenerating = false
}) => {
  const [prompt, setPrompt] = useState('');

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    if (prompt.trim() && !isGenerating) {
      onAIGenerate(prompt.trim());
    }
  };

  const examplePrompts = [
    'Log into my dashboard and take a screenshot',
    'Fill out a contact form and submit it',
    'Scrape product prices from an e-commerce site',
    'Check if a website is loading correctly',
  ];

  const handleExampleClick = (example: string) => {
    setPrompt(example);
  };

  return (
    <div className="bg-gradient-to-br from-[color:var(--color-accent-purple-900)]/30 via-[color:var(--color-primary-blue-900)]/20 to-[color:var(--color-neutral-gray-900)] border border-[color:var(--color-accent-purple-500)]/30 rounded-lg p-5">
      <div className="flex items-center gap-3 mb-4">
        <div className="flex items-center justify-center w-10 h-10 bg-[color:var(--color-accent-purple-500)]/20 rounded-lg">
          <svg className="w-5 h-5 text-[color:var(--color-accent-purple-400)]" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M13 10V3L4 14h7v7l9-11h-7z" />
          </svg>
        </div>
        <div>
        <h3 className="text-surface font-medium">Quick Start</h3>
          <p className="text-sm text-[color:var(--color-neutral-gray-400)]">Describe what you want to automate</p>
        </div>
      </div>

      <form onSubmit={handleSubmit} className="mb-4">
        <div className="relative">
          <input
            type="text"
            value={prompt}
            onChange={(e) => setPrompt(e.target.value)}
            placeholder="e.g., Log into example.com and take a screenshot of the dashboard..."
            className="w-full px-4 py-3 pr-24 bg-[color:var(--color-neutral-gray-800)]/80 border border-[color:var(--color-neutral-gray-600)]/50 rounded-lg text-surface placeholder-[color:var(--color-neutral-gray-500)] focus:outline-none focus:border-[color:var(--color-accent-purple-500)]/50 focus:ring-1 focus:ring-[color:var(--color-accent-purple-500)]/30 transition-colors"
            disabled={isGenerating}
          />
          <button
            type="submit"
            disabled={!prompt.trim() || isGenerating}
            className="absolute right-2 top-1/2 -translate-y-1/2 px-3 py-1.5 bg-[color:var(--color-accent-purple-600)] hover:bg-[color:var(--color-accent-purple-500)] disabled:bg-[color:var(--color-neutral-gray-600)] disabled:cursor-not-allowed text-[color:var(--color-contrast-light)] text-sm font-medium rounded-md transition-colors flex items-center gap-1.5"
          >
            {isGenerating ? (
              <>
                <div className="w-3.5 h-3.5 border-2 border-[color:var(--color-contrast-light)]/30 border-t-white rounded-full animate-spin" />
                Generating...
              </>
            ) : (
              <>
                <svg className="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                  <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M13 10V3L4 14h7v7l9-11h-7z" />
                </svg>
                Generate
              </>
            )}
          </button>
        </div>
      </form>

      <div className="flex flex-wrap gap-2 mb-4">
        {examplePrompts.map((example, index) => (
          <button
            key={index}
            onClick={() => handleExampleClick(example)}
            className="px-2.5 py-1 text-xs text-[color:var(--color-neutral-gray-400)] bg-[color:var(--color-neutral-gray-800)]/50 hover:bg-[color:var(--color-neutral-gray-700)]/50 hover:text-[color:var(--color-neutral-gray-300)] border border-[color:var(--color-neutral-gray-700)]/50 rounded-full transition-colors"
          >
            {example.length > 35 ? example.slice(0, 35) + '...' : example}
          </button>
        ))}
      </div>

      <div className="flex items-center gap-3 pt-3 border-t border-[color:var(--color-neutral-gray-700)]/50">
        <span className="text-xs text-[color:var(--color-neutral-gray-500)]">or</span>
        <button
          onClick={onCreateManual}
          className="text-sm text-[color:var(--color-primary-blue-400)] hover:text-[color:var(--color-primary-blue-300)] transition-colors flex items-center gap-1.5"
        >
          <svg className="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M12 6v6m0 0v6m0-6h6m-6 0H6" />
          </svg>
          Create workflow manually
        </button>
      </div>
    </div>
  );
};
