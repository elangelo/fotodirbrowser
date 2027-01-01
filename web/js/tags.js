// Tag editor: the tags as chips with an × to remove them, and an input to add one.

/**
 * Show tags as chips in container, followed by an input to add a tag.
 * After every change onChange(newTags) gets the complete new list.
 * @param {HTMLElement} container - where the editor goes; its old content is replaced
 * @param {string[]} tags - the current tags
 * @param {Function} onChange - called with the new list of tags
 */
export function renderTagEditor(container, tags, onChange) {
    container.innerHTML = '';

    for (const tag of tags) {
        const chip = document.createElement('span');
        chip.className = 'tag-chip';
        chip.textContent = tag; // textContent, not innerHTML: a tag can never inject HTML

        const remove = document.createElement('button');
        remove.textContent = '×';
        remove.title = `Remove ${tag}`;
        remove.addEventListener('click', (e) => {
            e.stopPropagation();
            onChange(tags.filter(t => t !== tag));
        });
        chip.appendChild(remove);
        container.appendChild(chip);
    }

    const input = document.createElement('input');
    input.className = 'tag-input';
    input.setAttribute('list', 'tag-suggestions'); // suggestions from the <datalist> in index.html
    input.placeholder = '+ tag';
    input.addEventListener('keydown', (e) => {
        e.stopPropagation(); // typing here must not trigger shortcuts such as f, Space or Delete
        if (e.key === 'Enter' && input.value.trim() !== '') {
            onChange([...tags, input.value.trim()]);
        }
    });
    container.appendChild(input);
}

/**
 * Fill the <datalist id="tag-suggestions"> with every tag in use.
 * @param {API} api - the API object from api.js
 */
export async function refreshSuggestions(api) {
    const list = document.getElementById('tag-suggestions');
    const tags = await api.getTags();
    list.innerHTML = '';
    for (const tag of tags) {
        const option = document.createElement('option');
        option.value = tag.name;
        list.appendChild(option);
    }
}