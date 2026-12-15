import React, { useState, useEffect, useRef } from 'react';
import { useParams, useNavigate, Link } from 'react-router-dom';
import { useModal } from '../components/ModalContext';
import { apiFetch } from '../api';
import { Icon } from '../components/ui';

const SCAN_POLL_MS = 2000;
const SCAN_TERMINAL = ['completed', 'failed'];

export default function Library() {
  const { artistId } = useParams();
  const navigate = useNavigate();
  const { showAlert } = useModal();
  const [artists, setArtists] = useState([]);
  const [albums, setAlbums] = useState([]);
  const [scanning, setScanning] = useState(false);
  const scanPollRef = useRef(null);

  // Mount-only: load the artists once and stop any scan poll on unmount.
  // The latest closures are read through a ref so the effect does not
  // re-run (and refetch) whenever the selected artist changes.
  const latest = useRef({});
  useEffect(() => {
    const current = latest.current;
    current.fetchArtists();
    current.resumeRunningScan();
    return () => current.stopScanWatch();
  }, []);

  const fetchArtists = async () => {
    try {
      const res = await apiFetch('/library/artists');
      const data = await res.json();
      const list = data || [];
      setArtists(list);
      // If no artist selected, select the first one automatically
      if (list.length > 0 && !artistId) {
        navigate(`/library/${list[0].id}`, { replace: true });
      }
    } catch (e) {
      console.error('Failed to load artists', e);
    }
  };

  useEffect(() => {
    if (artistId) {
      apiFetch(`/library/artists/${artistId}/albums`)
        .then((r) => r.json())
        .then((data) => setAlbums(data || []))
        .catch((err) => console.error('Error loading albums', err));
    }
  }, [artistId]);

  const stopScanWatch = () => {
    if (scanPollRef.current) {
      clearInterval(scanPollRef.current);
      scanPollRef.current = null;
    }
  };

  // The newest scan job, or null when there is none. The server runs at
  // most one scan at a time and creates the job before POST /library/scan
  // returns, so the newest scan job is always the one to follow.
  const latestScanJob = async () => {
    const res = await apiFetch('/jobs?type=scan&limit=1');
    const data = (await res.json()) || {};
    return (data.jobs || [])[0] || null;
  };

  // True once the newest scan reached a terminal state. Failed scans end
  // the watch too: a scan that dies partway may already have written
  // artists to the library, so they refetch in both cases.
  const scanSettled = async () => {
    let job;
    try {
      job = await latestScanJob();
    } catch (e) {
      return false; // transient network error: keep watching
    }
    return !job || SCAN_TERMINAL.includes(job.status);
  };

  const finishScanWatch = () => {
    stopScanWatch();
    setScanning(false);
    fetchArtists();
  };

  const watchScanCompletion = async () => {
    stopScanWatch();
    if (await scanSettled()) {
      finishScanWatch();
      return;
    }
    scanPollRef.current = setInterval(async () => {
      if (await scanSettled()) finishScanWatch();
    }, SCAN_POLL_MS);
  };

  // A scan that is already running (started elsewhere, or before a page
  // reload) keeps the SCAN button busy until it ends.
  const resumeRunningScan = async () => {
    try {
      const job = await latestScanJob();
      if (job && !SCAN_TERMINAL.includes(job.status)) {
        setScanning(true);
        watchScanCompletion();
      }
    } catch (e) {
      // No job list: the button simply stays available.
    }
  };

  latest.current.fetchArtists = fetchArtists;
  latest.current.stopScanWatch = stopScanWatch;
  latest.current.resumeRunningScan = resumeRunningScan;

  const triggerScan = async () => {
    setScanning(true);
    try {
      const res = await apiFetch('/library/scan', { method: 'POST' });
      if (res.status === 409) {
        showAlert(
          'Scan already running',
          'A library scan is already in progress. Follow it in the Jobs tab.',
        );
        watchScanCompletion();
        return;
      }
      if (!res.ok) throw new Error('Failed to start scan');
      showAlert(
        'Library scan started',
        'The scan runs in the background. Follow its progress in the Jobs tab.',
      );
      // Keep the button busy until the scan job reaches a terminal
      // state, then refetch so newly scanned artists appear.
      watchScanCompletion();
    } catch (e) {
      setScanning(false);
      showAlert('Error', e.message);
    }
  };

  return (
    <div className="library-layout">
      <h1 className="sr-only">Library</h1>
      {/* Sidebar: Artist List */}
      <div className="artist-list">
        <div className="artist-list-head">
          <h2 className="artist-list-title">Artists</h2>
          <button
            className="btn-secondary btn-compact"
            onClick={triggerScan}
            disabled={scanning}
            title="Rescan the music library"
          >
            <Icon name="scan" size={14} className={scanning ? 'spin' : ''} />
            {scanning ? '...' : 'SCAN'}
          </button>
        </div>
        <div className="artist-list-scroll">
          {artists.map((artist) => (
            <Link
              key={artist.id}
              to={`/library/${artist.id}`}
              className={`artist-link ${artistId === artist.id ? 'active' : ''}`}
            >
              {artist.name}
            </Link>
          ))}
        </div>
      </div>

      {/* Main: Album Grid */}
      <div className="album-pane">
        <h2 className="album-pane-title">Albums</h2>
        {albums.length === 0 ? (
          <div className="card album-empty">
            <p>No albums found for this artist.</p>
          </div>
        ) : (
          <div className="album-grid">
            {albums.map((album) => (
              <Link
                key={album.id}
                to={`/library/${artistId}/${album.id}`}
                className="card album-link"
                onMouseEnter={(e) => {
                  e.currentTarget.style.transform = 'translateY(-4px)';
                  e.currentTarget.style.borderColor = 'var(--accent)';
                }}
                onMouseLeave={(e) => {
                  e.currentTarget.style.transform = 'none';
                  e.currentTarget.style.borderColor = 'var(--border)';
                }}
              >
                <div className="album-cover">
                  {album.cover_art ? (
                    <img
                      src={window.location.origin + album.cover_art}
                      alt=""
                      onError={(e) => {
                        e.target.onerror = null;
                        e.target.style.display = 'none';
                        e.target.parentNode.innerHTML = '<span style="font-size: 40px">🎵</span>';
                      }}
                    />
                  ) : (
                    <span style={{ fontSize: 40 }}>🎵</span>
                  )}
                </div>
                <div className="album-title">{album.title}</div>
                <div className="album-artist">{album.artist}</div>
              </Link>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
