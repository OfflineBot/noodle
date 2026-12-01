// Keyboard first navigation: fewer mouse trips for the common moves.
document.addEventListener('keydown', (event) => {
    const typing = /^(INPUT|TEXTAREA|SELECT)$/.test(document.activeElement.tagName);
    if (event.metaKey || event.ctrlKey || event.altKey) return;

    if (event.key === '/' && !typing) {
        event.preventDefault();
        document.querySelector('[data-search]')?.focus();
        return;
    }
    if (typing) return;

    if (event.key === 'f') {
        const filter = document.querySelector('[data-filter]');
        if (filter) {
            event.preventDefault();
            filter.focus();
            return;
        }
    }
    if (event.key >= '1' && event.key <= '9') {
        const tab = document.querySelectorAll('[data-tab]')[Number(event.key) - 1];
        if (tab) location.href = tab.href;
        return;
    }
    const target = document.querySelector(`[data-key="${event.key}"]`);
    if (target) {
        event.preventDefault();
        target.click();
    }
});

// Filtering a long file list happens in the page, no round trip.
const filter = document.querySelector('[data-filter]');
if (filter) {
    filter.addEventListener('input', () => {
        const needle = filter.value.trim().toLowerCase();
        document.querySelectorAll('[data-rows] tr').forEach((row) => {
            row.hidden = needle !== '' && !row.textContent.toLowerCase().includes(needle);
        });
    });
}

// A chip applies at once: one click instead of click plus save.
document.querySelectorAll('[data-submit]').forEach((input) => {
    input.addEventListener('change', () => input.form?.requestSubmit());
});

// Live preview for the markdown editor: the server renders what is typed.
const editor = document.querySelector('[data-preview]');
const preview = document.querySelector('[data-preview-target]');
if (editor && preview) {
    let pending;
    editor.addEventListener('input', () => {
        clearTimeout(pending);
        pending = setTimeout(async () => {
            const body = new URLSearchParams({ markdown: editor.value });
            const response = await fetch('/preview', { method: 'POST', body });
            if (response.ok) preview.innerHTML = await response.text();
        }, 250);
    });
}

// While Moodle is read the sidebar shows the current step; reload once it is done.
const statusBox = document.querySelector('[data-sync-status]');
if (statusBox) {
    const isRunning = () => statusBox.querySelector('[data-sync]')?.dataset.sync === 'running';
    let wasRunning = isRunning();
    const poll = async () => {
        const response = await fetch('/sync/status');
        if (response.ok) {
            statusBox.innerHTML = await response.text();
            if (wasRunning && !isRunning()) {
                location.reload();
                return;
            }
            wasRunning = isRunning();
        }
        // Follow a running sync closely, idle along otherwise.
        setTimeout(poll, wasRunning ? 2000 : 15000);
    };
    setTimeout(poll, wasRunning ? 2000 : 15000);
}
