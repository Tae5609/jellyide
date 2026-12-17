import React, { createContext, useContext, useState, useEffect, useId } from 'react';
import { useDialog } from './a11y';
import { Icon } from './ui';

const ModalContext = createContext();

export function ModalProvider({ children }) {
  const [modal, setModal] = useState(null);

  // Esc to close support
  useEffect(() => {
    const handleKeyDown = (e) => {
      if (e.key === 'Escape' && modal) {
        if (modal.type === 'confirm' && modal.onCancel) modal.onCancel();
        else if (modal.type === 'alert' && modal.onConfirm) modal.onConfirm();
        setModal(null);
      }
    };
    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, [modal]);

  // An alert titled "Error" (or "... failed") is drawn as an error.
  const showAlert = (title, message) => {
    return new Promise((resolve) => {
      setModal({
        type: 'alert',
        tone: /^error$|failed$/i.test(String(title).trim()) ? 'error' : 'info',
        title,
        message,
        onConfirm: () => {
          setModal(null);
          resolve(true);
        },
      });
    });
  };

  const showConfirm = (title, message) => {
    return new Promise((resolve) => {
      setModal({
        type: 'confirm',
        title,
        message,
        onConfirm: () => {
          setModal(null);
          resolve(true);
        },
        onCancel: () => {
          setModal(null);
          resolve(false);
        },
      });
    });
  };

  // isOpen lets pages pause global keyboard shortcuts while a modal is up.
  return (
    <ModalContext.Provider value={{ showAlert, showConfirm, isOpen: modal !== null }}>
      {children}
      {modal && <ModalDialog modal={modal} />}
    </ModalContext.Provider>
  );
}

// ModalDialog renders the app's alert/confirm modal: an alertdialog with
// focus moved inside (Cancel first, the safe choice) and returned after.
function ModalDialog({ modal }) {
  const ref = useDialog();
  const id = useId();
  return (
    <div
      className="modal-backdrop"
      onMouseDown={(e) => {
        // A press on the dimmed area (not inside the box) dismisses the
        // modal: OK for an alert, Cancel for a confirm (the safe choice).
        if (e.target !== e.currentTarget) return;
        if (modal.type === 'confirm') modal.onCancel();
        else modal.onConfirm();
      }}
    >
      <div
        ref={ref}
        tabIndex={-1}
        role="alertdialog"
        aria-modal="true"
        aria-labelledby={`${id}-title`}
        aria-describedby={`${id}-message`}
        className={`modal-content fade-in-up${modal.tone === 'error' ? ' modal-error' : ''}`}
      >
        <h2 className="modal-title" id={`${id}-title`}>
          {modal.tone === 'error' && <Icon name="xCircle" size={22} className="modal-title-icon" />}
          {modal.title}
        </h2>
        <p className="modal-message" id={`${id}-message`}>
          {modal.message}
        </p>
        <div className="modal-actions">
          {modal.type === 'confirm' && (
            <button className="btn-secondary" onClick={modal.onCancel}>
              Cancel
            </button>
          )}
          <button className="btn-primary" onClick={modal.onConfirm}>
            {modal.type === 'confirm' ? 'Confirm' : 'OK'}
          </button>
        </div>
      </div>
    </div>
  );
}

export const useModal = () => useContext(ModalContext);
