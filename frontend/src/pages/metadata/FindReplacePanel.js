import React, { useState } from 'react';
import { PREVIEW_FIELDS } from './useEditorState';
import { Icon, Select } from '../../components/ui';

const OPERATIONS = [
  { value: 'replace', label: 'Replace Text' },
  { value: 'prefix', label: 'Add Prefix' },
  { value: 'suffix', label: 'Add Suffix' },
  { value: 'regex', label: 'Regex Replace' },
];

// FindReplacePanel runs the existing replace / prefix / suffix / regex
// operations on any text field. Operations are previewed server-side
// (POST /metadata/preview) and the result is staged as pending edits.
export default function FindReplacePanel({ trackIds, analysis, onPreview, onNotice, onError }) {
  const [field, setField] = useState('title');
  const [action, setAction] = useState('replace');
  const [target, setTarget] = useState('');
  const [value, setValue] = useState('');
  const [busy, setBusy] = useState(false);

  const needsTarget = action === 'replace' || action === 'regex';

  const run = async (overrides = {}) => {
    const req = {
      action: overrides.action || action,
      target: overrides.target !== undefined ? overrides.target : target,
      value: overrides.value !== undefined ? overrides.value : value,
      field: overrides.field || field,
    };
    setBusy(true);
    try {
      const n = await onPreview(req);
      onNotice(`${n} change${n === 1 ? '' : 's'} staged as pending edits`);
    } catch (e) {
      onError(e.message);
    } finally {
      setBusy(false);
    }
  };

  const runSuggestion = (text) => {
    setAction('replace');
    setTarget(text);
    setValue('');
    run({ action: 'replace', target: text, value: '', field: 'title' });
  };

  return (
    <section className="bulk-section">
      <h2 className="bulk-heading">
        <Icon name="search" size={15} />
        Find &amp; Replace
      </h2>
      <div className="bulk-edit-form">
        <Select
          aria-label="Field"
          value={field}
          onChange={setField}
          options={PREVIEW_FIELDS.map((f) => ({ value: f.key, label: f.label }))}
        />
        <Select aria-label="Operation" value={action} onChange={setAction} options={OPERATIONS} />
        {needsTarget && (
          <input
            id="find-replace-target"
            value={target}
            onChange={(e) => setTarget(e.target.value)}
            placeholder="Target string"
          />
        )}
        <input value={value} onChange={(e) => setValue(e.target.value)} placeholder="New value" />
        <button
          type="button"
          className="btn-secondary"
          onClick={() => run()}
          disabled={busy || trackIds.length === 0}
        >
          <Icon name="replace" />
          {busy ? 'Running…' : 'Run Transformation'}
        </button>
      </div>

      <div className="cleanup-section">
        <h3 className="cleanup-heading">
          <Icon name="sparkles" size={15} />
          Cleanup Suggestions
        </h3>

        {!analysis ? (
          <p className="bulk-analyzing">Analyzing album patterns...</p>
        ) : (
          <div className="suggestion-list">
            {analysis.suggestions?.map((p, i) => (
              <div className="suggestion" key={i}>
                <div className="suggestion-text">"{p.text}"</div>
                <div className="suggestion-count">Found in {p.count} tracks</div>
                <button
                  type="button"
                  className="btn-secondary suggestion-btn"
                  onClick={() => runSuggestion(p.text)}
                  disabled={busy}
                >
                  <Icon name="trash" size={14} />
                  Remove this pattern
                </button>
              </div>
            ))}

            {!analysis.suggestions?.length && (
              <p className="suggestion-empty">No significant patterns detected.</p>
            )}
          </div>
        )}
      </div>
    </section>
  );
}
