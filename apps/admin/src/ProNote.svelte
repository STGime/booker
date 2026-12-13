<script>
  // A plan limit, said plainly: what is included in which plan, and where
  // to change the plan (onUpgrade: Settings → Billing; none in testing).
  let { t, text, onUpgrade = null } = $props();
</script>

<p class="pronote" role="note">
  <span class="badge">Pro</span>
  <span>{text}{#if onUpgrade}{' '}<button type="button" class="linkish" onclick={onUpgrade}>{t('proUpgrade')}</button>{/if}</span>
</p>

<style>
  .pronote { display: flex; gap: 10px; align-items: flex-start; margin: 0 0 12px; padding: 10px 12px; border: 1px solid var(--line); border-radius: 10px; background: var(--primary-soft); color: var(--ink); font-size: 0.92rem; line-height: 1.45; }
  .badge { flex: none; padding: 1px 8px; border-radius: 999px; background: var(--primary); color: #fff; font-size: 0.75rem; font-weight: 600; line-height: 1.6; }
  .linkish { background: none; border: 0; padding: 0; color: var(--primary-ink); text-decoration: underline; cursor: pointer; font: inherit; }
</style>
