import React, { useState } from 'react';
import { AlertCircle, BookOpen, CheckCircle, DollarSign, FileText, Plus, XCircle } from 'lucide-react';
import axios from 'axios';
import { buildApiUrl } from '@vrooli/api-base';
import { Button } from '@vrooli/react-component-library/Button/2';

function webLink(value) {
  try { const url = new URL(value); return ['http:', 'https:'].includes(url.protocol) && !url.username && !url.password; }
  catch { return false; }
}

export default function APIDetailsDialog({ selectedAPI, onClose, onRefresh, onFeedback, apiBaseUrl }) {
  const [showAddNote, setShowAddNote] = useState(false);
  const [newNote, setNewNote] = useState({ content: '', type: 'tip' });
  const getNoteIcon = (type) => {
    switch (type) {
      case 'gotcha': case 'warning': return <AlertCircle className="note-icon warning" />;
      case 'success': return <CheckCircle className="note-icon success" />;
      case 'failure': return <XCircle className="note-icon failure" />;
      default: return <FileText className="note-icon info" />;
    }
  };
  const getStatusBadge = (status) => {
    const statusClasses = { active: 'badge-success', deprecated: 'badge-warning', sunset: 'badge-error', beta: 'badge-info' };
    return <span className={`badge ${statusClasses[status] || 'badge-default'}`}>{status}</span>;
  };
  const handleAddNote = async () => {
    if (!selectedAPI || !newNote.content.trim()) return;
    try {
      await axios.post(buildApiUrl(`/apis/${selectedAPI.api.id}/notes`, { baseUrl: apiBaseUrl }), newNote);
      await onRefresh();
      setNewNote({ content: '', type: 'tip' });
      setShowAddNote(false);
      onFeedback('Note added successfully!');
    } catch {
      onFeedback('Failed to add note');
    }
  };
  return (
      <div className="modal-overlay" onClick={onClose}>
          <div className="modal" role="dialog" aria-modal="true" aria-label={selectedAPI.api.name} onClick={(e) => e.stopPropagation()}>
            <div className="modal-header">
              <h2>{selectedAPI.api.name}</h2>
              {getStatusBadge(selectedAPI.api.status)}
              <Button className="close-button" variant="ghost" size="icon" aria-label="Close API details" onClick={onClose}>×</Button>
            </div>
            
            <div className="modal-body">
              <div className="api-details">
                <div className="detail-row">
                  <span className="detail-label">Provider:</span>
                  <span>{selectedAPI.api.provider}</span>
                </div>
                <div className="detail-row">
                  <span className="detail-label">Category:</span>
                  <span>{selectedAPI.api.category || 'N/A'}</span>
                </div>
                <div className="detail-row">
                  <span className="detail-label">Auth Type:</span>
                  <span>{selectedAPI.api.auth_type || 'N/A'}</span>
                </div>
                <div className="detail-row">
                  <span className="detail-label">Description:</span>
                  <p>{selectedAPI.api.description}</p>
                </div>
                
                {webLink(selectedAPI.api.base_url) && (
                  <div className="detail-row">
                    <span className="detail-label">Base URL:</span>
                    <a href={selectedAPI.api.base_url} target="_blank" rel="noopener noreferrer">
                      {selectedAPI.api.base_url}
                    </a>
                  </div>
                )}
                
                {webLink(selectedAPI.api.documentation_url) && (
                  <div className="detail-row">
                    <span className="detail-label">Documentation:</span>
                    <a href={selectedAPI.api.documentation_url} target="_blank" rel="noopener noreferrer">
                      <BookOpen size={14} /> View Docs
                    </a>
                  </div>
                )}
                
                {webLink(selectedAPI.api.pricing_url) && (
                  <div className="detail-row">
                    <span className="detail-label">Pricing:</span>
                    <a href={selectedAPI.api.pricing_url} target="_blank" rel="noopener noreferrer">
                      <DollarSign size={14} /> View Pricing
                    </a>
                  </div>
                )}
                
                {selectedAPI.api.tags && selectedAPI.api.tags.length > 0 && (
                  <div className="detail-row">
                    <span className="detail-label">Tags:</span>
                    <div className="tags-list">
                      {selectedAPI.api.tags.map((tag, idx) => (
                        <span key={idx} className="tag">{tag}</span>
                      ))}
                    </div>
                  </div>
                )}
              </div>

              <div className="notes-section">
                <div className="notes-header">
                  <h3>Notes & Gotchas</h3>
                  <Button
                    className="add-note-button"
                    variant="primary"
                    onClick={() => setShowAddNote(!showAddNote)}
                  >
                    <Plus size={16} /> Add Note
                  </Button>
                </div>
                
                {showAddNote && (
                  <div className="add-note-form">
                    <select aria-label="Note type"
                      value={newNote.type}
                      onChange={(e) => setNewNote({...newNote, type: e.target.value})}
                      className="note-type-select"
                    >
                      <option value="tip">Tip</option>
                      <option value="gotcha">Gotcha</option>
                      <option value="warning">Warning</option>
                      <option value="example">Example</option>
                      <option value="success">Success Story</option>
                      <option value="failure">Failure/Issue</option>
                    </select>
                    <textarea
                      placeholder="Enter your note..."
                      value={newNote.content}
                      onChange={(e) => setNewNote({...newNote, content: e.target.value})}
                      className="note-input"
                      rows={3}
                    />
                    <div className="note-actions">
                      <Button onClick={handleAddNote} className="save-note-button" variant="primary">Save</Button>
                      <Button onClick={() => setShowAddNote(false)} className="cancel-note-button" variant="secondary">Cancel</Button>
                    </div>
                  </div>
                )}
                
                <div className="notes-list">
                  {selectedAPI.notes && selectedAPI.notes.length > 0 ? (
                    selectedAPI.notes.map((note) => (
                      <div key={note.id} className={`note note-${note.type}`}>
                        <div className="note-header">
                          {getNoteIcon(note.type)}
                          <span className="note-type">{note.type.toUpperCase()}</span>
                          <span className="note-date">
                            {new Date(note.created_at).toLocaleDateString()}
                          </span>
                        </div>
                        <p className="note-content">{note.content}</p>
                        <span className="note-author">by {note.created_by}</span>
                      </div>
                    ))
                  ) : (
                    <p className="no-notes">No notes yet. Be the first to add one!</p>
                  )}
                </div>
              </div>
            </div>
          </div>
        </div>

  );
}
