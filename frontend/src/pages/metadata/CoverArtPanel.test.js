import React from 'react';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import CoverArtPanel from './CoverArtPanel';

function renderPanel(lookupCoverUrl) {
  render(
    <CoverArtPanel
      albumId="a1"
      coverKey={0}
      lookupCoverUrl={lookupCoverUrl}
      onDone={jest.fn()}
      onError={jest.fn()}
    />,
  );
}

const jsonResponse = (body) =>
  new Response(JSON.stringify(body), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  });

// mockCoverUploadApi answers the upload POST with a job that is already
// completed, so the panel's waitForJob resolves on the first poll.
function mockCoverUploadApi() {
  global.fetch = jest.fn(async (url, init = {}) => {
    if (url === '/api/library/albums/a1/cover' && init.method === 'POST') {
      return jsonResponse({ job_id: 'j1' });
    }
    if (url === '/api/jobs/j1') {
      return jsonResponse({ id: 'j1', status: 'completed' });
    }
    return new Response(JSON.stringify({ error: 'not found' }), { status: 404 });
  });
  return global.fetch;
}

describe('CoverArtPanel', () => {
  test('Use from lookup is disabled until a lookup applied with the cover option', () => {
    renderPanel('');
    const btn = screen.getByRole('button', { name: /Use from lookup/ });
    expect(btn).toBeDisabled();
    expect(btn).toHaveAttribute(
      'title',
      'Apply a release in the MusicBrainz lookup with "Set cover art from release" checked first',
    );
  });

  test('Use from lookup retries the release cover once a lookup set it', () => {
    renderPanel('https://coverartarchive.org/release/m1/front');
    const btn = screen.getByRole('button', { name: /Use from lookup/ });
    expect(btn).toBeEnabled();
    expect(btn).toHaveAttribute(
      'title',
      'Re-download the cover from the selected MusicBrainz release',
    );
  });

  test('files with an unrecognised mime type reach the upload POST', async () => {
    for (const type of ['image/webp', '']) {
      const onDone = jest.fn();
      const onError = jest.fn();
      const fetchMock = mockCoverUploadApi();
      const { container } = render(
        <CoverArtPanel
          albumId="a1"
          coverKey={0}
          lookupCoverUrl=""
          onDone={onDone}
          onError={onError}
        />,
      );

      // The backend content sniff is the single source of truth, so the
      // client must not reject the file before the POST.
      const file = new File(['bytes'], 'cover.webp', { type });
      fireEvent.drop(container.querySelector('.cover-drop'), {
        dataTransfer: { files: [file] },
      });

      await waitFor(() => expect(onDone).toHaveBeenCalledTimes(1));
      expect(onError).not.toHaveBeenCalled();
      const upload = fetchMock.mock.calls.find(
        ([url, init]) => url === '/api/library/albums/a1/cover' && init.method === 'POST',
      );
      expect(upload).toBeDefined();
      cleanup();
    }
  });
});
