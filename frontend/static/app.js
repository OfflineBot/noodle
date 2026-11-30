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
