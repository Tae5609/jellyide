import React from 'react';
import { render, screen, fireEvent } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { ModalProvider, useModal } from './ModalContext';

function Harness({ onResult }) {
  const { showAlert, showConfirm } = useModal();
  return (
    <>
      <button onClick={() => showAlert('Error', 'bad image').then(onResult)}>alert</button>
      <button onClick={() => showAlert('Saved', 'done')}>info</button>
      <button onClick={() => showConfirm('Sure?', 'really').then(onResult)}>confirm</button>
    </>
  );
}

const setup = (onResult = jest.fn()) => {
  render(
    <ModalProvider>
      <Harness onResult={onResult} />
    </ModalProvider>,
  );
  return onResult;
};

const backdrop = () => document.querySelector('.modal-backdrop');

describe('ModalProvider', () => {
  test('an Error alert is styled as an error', async () => {
    setup();
    await userEvent.click(screen.getByText('alert'));
    expect(screen.getByRole('alertdialog')).toHaveClass('modal-error');
    await userEvent.click(screen.getByText('info'));
    expect(screen.getByRole('alertdialog')).not.toHaveClass('modal-error');
  });

  test('pressing outside the box dismisses an alert', async () => {
    const onResult = setup();
    await userEvent.click(screen.getByText('alert'));
    fireEvent.mouseDown(backdrop());
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
    await Promise.resolve();
    expect(onResult).toHaveBeenCalledWith(true);
  });

  test('pressing outside cancels a confirm; pressing inside does nothing', async () => {
    const onResult = setup();
    await userEvent.click(screen.getByText('confirm'));
    fireEvent.mouseDown(screen.getByRole('alertdialog'));
    expect(screen.getByRole('alertdialog')).toBeInTheDocument();
    fireEvent.mouseDown(backdrop());
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
    await Promise.resolve();
    expect(onResult).toHaveBeenCalledWith(false);
  });
});
