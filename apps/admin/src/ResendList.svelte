<script>
  // Lists the e-mails a booking can send again, one per row, so the number of options is clear.
  let { kinds = [], t, onsend } = $props();
</script>

{#if kinds.length}
  <div class="resend">
    <h4>{t('emailResendTitle')}</h4>
    <ul>
      {#each kinds as k (k)}
        <li><button type="button" class="linkish" onclick={() => onsend(k)}>{t(`email_kind_${k}`)}</button></li>
      {/each}
    </ul>
  </div>
{/if}

<style>
  .resend { margin-top: 6px; font-size: 0.85rem; }
  .resend h4 { margin: 0 0 2px; font-size: 0.85rem; font-weight: 600; color: var(--muted); }
  .resend ul { list-style: disc; margin: 0; padding-left: 1.2em; }
  .resend li { padding: 2px 0; }
  .linkish { background: none; border: 0; padding: 0; min-height: 0; color: var(--primary-ink); text-decoration: underline; cursor: pointer; font: inherit; text-align: left; }
</style>
