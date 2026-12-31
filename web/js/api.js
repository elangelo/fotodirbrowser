// API module: talks to the Go server.
export class API {
    /**
     * Get one folder: breadcrumbs, previous/next folder, subfolders and media.
     * @param {string} path - Folder path, e.g. "/2020"
     * @param {string} sort - "taken" (capture time) or "name"
     * @param {boolean} withHidden - also list hidden ("deleted") photos and folders
     * @returns {Promise<Object>} The /api/dir answer
     */
    async getDir(path = '/', sort = 'taken', withHidden = false) {
        let url = `/api/dir?path=${encodeURIComponent(path)}&sort=${sort}`;
        if (withHidden) {
            url += '&hidden=1';
        }
        const response = await fetch(url);
        if (!response.ok) {
            throw new Error(`HTTP error! status: ${response.status}`);
        }
        return response.json();
    }
}
