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
    let wasRunning = statusBox.querySelector('[data-sync]')?.dataset.sync === 'running';
    setInterval(async () => {
        const response = await fetch('/sync/status');
        if (!response.ok) return;
        statusBox.innerHTML = await response.text();
        const running = statusBox.querySelector('[data-sync]')?.dataset.sync === 'running';
        if (wasRunning && !running) location.reload();
        wasRunning = running;
    }, 2000);
}
