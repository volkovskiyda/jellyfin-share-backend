<script>
  export let error;
  export let token = '';

  const errorMessages = {
    404: {
      title: 'Not Found',
      icon: '🔍',
      description: 'This share link doesn\'t exist or may have been removed.'
    },
    410: {
      title: 'No Longer Available',
      icon: '⏰',
      description: 'This share has expired or been revoked.'
    },
    403: {
      title: 'Access Denied',
      icon: '🚫',
      description: 'You don\'t have permission to view this content.'
    },
    default: {
      title: 'Something Went Wrong',
      icon: '❌',
      description: 'An error occurred while loading this share.'
    }
  };

  $: errorInfo = errorMessages[error?.status] || errorMessages.default;
  $: canRequestProlongation = error?.status === 410 && !!token;

  let prolongState = 'idle'; // idle | submitting | sent | pending | error
  let prolongMessage = '';

  function formatTimeAgo(dateStr) {
    const diff = Date.now() - new Date(dateStr).getTime();
    const minutes = Math.floor(diff / 60000);
    const hours = Math.floor(minutes / 60);
    const days = Math.floor(hours / 24);
    if (days > 0) return `${days}d ago`;
    if (hours > 0) return `${hours}h ago`;
    if (minutes > 0) return `${minutes}m ago`;
    return 'just now';
  }

  async function requestProlongation() {
    prolongState = 'submitting';
    prolongMessage = '';
    try {
      const response = await fetch(`/api/public/shares/${token}/prolongation-request`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' }
      });
      const data = await response.json().catch(() => ({}));
      if (response.status === 201) {
        prolongState = 'sent';
        prolongMessage = 'Request sent — the admin will review it.';
      } else if (response.status === 200) {
        prolongState = 'pending';
        prolongMessage = data.requestedAt
          ? `Already requested ${formatTimeAgo(data.requestedAt)} — waiting for admin.`
          : 'Already requested — waiting for admin.';
      } else if (response.status === 409) {
        prolongState = 'error';
        prolongMessage = 'This share is still active — try refreshing.';
      } else if (response.status === 410) {
        prolongState = 'error';
        prolongMessage = 'This share was revoked and cannot be extended.';
      } else {
        prolongState = 'error';
        prolongMessage = data.error || 'Failed to send request. Please try again.';
      }
    } catch (e) {
      prolongState = 'error';
      prolongMessage = 'Failed to connect to server.';
    }
  }
</script>

<div class="error-container">
  <div class="error-card">
    <div class="error-icon">{errorInfo.icon}</div>
    <h1>{errorInfo.title}</h1>
    <p class="description">{errorInfo.description}</p>
    {#if error?.message && error.message !== errorInfo.description}
      <p class="detail">{error.message}</p>
    {/if}

    {#if canRequestProlongation}
      <div class="prolong-section">
        {#if prolongState === 'idle' || prolongState === 'submitting'}
          <button
            class="prolong-btn"
            on:click={requestProlongation}
            disabled={prolongState === 'submitting'}
          >
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true">
              <circle cx="12" cy="12" r="9"/>
              <path d="M12 7v5l3 2"/>
              <path d="M19 5v4M17 7h4"/>
            </svg>
            <span>{prolongState === 'submitting' ? 'Sending…' : 'Request +1 day'}</span>
          </button>
        {:else}
          <p class="prolong-status" class:success={prolongState === 'sent' || prolongState === 'pending'} class:error={prolongState === 'error'}>
            {prolongMessage}
          </p>
          {#if prolongState === 'error'}
            <button class="prolong-btn small" on:click={requestProlongation}>Try again</button>
          {/if}
        {/if}
      </div>
    {/if}
  </div>
</div>

<style>
  .error-container {
    display: flex;
    justify-content: center;
    align-items: center;
    min-height: 100vh;
    padding: 1rem;
  }

  .error-card {
    background: rgba(255, 255, 255, 0.05);
    border: 1px solid rgba(255, 255, 255, 0.1);
    border-radius: 16px;
    padding: 3rem;
    text-align: center;
    max-width: 400px;
  }

  .error-icon {
    font-size: 4rem;
    margin-bottom: 1rem;
  }

  h1 {
    font-size: 1.5rem;
    margin-bottom: 0.5rem;
    color: #fff;
  }

  .description {
    color: #a0a0a0;
    margin-bottom: 1rem;
  }

  .detail {
    color: #888;
    font-size: 0.875rem;
    padding-top: 1rem;
    border-top: 1px solid rgba(255, 255, 255, 0.1);
  }

  .prolong-section {
    margin-top: 1.5rem;
    padding-top: 1.5rem;
    border-top: 1px solid rgba(255, 255, 255, 0.1);
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.75rem;
  }

  .prolong-btn {
    display: inline-flex;
    align-items: center;
    gap: 0.5rem;
    background: rgba(0, 212, 255, 0.15);
    border: 1px solid rgba(0, 212, 255, 0.4);
    color: #00d4ff;
    padding: 0.65rem 1.25rem;
    border-radius: 8px;
    font-size: 0.95rem;
    cursor: pointer;
    transition: all 0.2s;
  }

  .prolong-btn:hover:not(:disabled) {
    background: rgba(0, 212, 255, 0.25);
    color: #fff;
  }

  .prolong-btn:disabled {
    opacity: 0.6;
    cursor: not-allowed;
  }

  .prolong-btn.small {
    padding: 0.4rem 0.9rem;
    font-size: 0.85rem;
  }

  .prolong-btn svg {
    width: 18px;
    height: 18px;
  }

  .prolong-status {
    margin: 0;
    font-size: 0.9rem;
    color: #a0a0a0;
  }

  .prolong-status.success {
    color: #00ff88;
  }

  .prolong-status.error {
    color: #ff6b6b;
  }
</style>
