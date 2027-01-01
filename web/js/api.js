// API module: talks to the Go server.
export class API {
    /**
     * Get one folder: breadcrumbs, previous/next folder, subfolders and media.
     * @param {string} path - Folder path, e.g. "/2020"
     * @param {string} sort - "taken" (capture time) or "name"
     * @param {boolean} withHidden - also list hidden ("deleted") photos and folders
     * @param {boolean} onlyFavorites - list only the photos with a heart
     * @returns {Promise<Object>} The /api/dir answer
     */
    async getDir(path = '/', sort = 'taken', withHidden = false, onlyFavorites = false) {
        let url = `/api/dir?path=${encodeURIComponent(path)}&sort=${sort}`;
        if (withHidden) {
            url += '&hidden=1';
        }
        if (onlyFavorites) {
            url += '&favorites=1';
        }
        return this.request('GET', url);
    }

    /** Every tag in use, as [{name, count}]. */
    async getTags() {
        return this.request('GET', '/api/tags');
    }

    /** Replace the tags of one photo; answers with the tags as the server stored them. */
    async setMediaTags(id, tags) {
        return this.request('PUT', `/api/media/${id}/tags`, tags);
    }

    /** Replace the tags of one folder; answers with the tags as stored. */
    async setFolderTags(path, tags) {
        return this.request('PUT', `/api/folder/tags?path=${encodeURIComponent(path)}`, tags);
    }

    /** Add and remove tags on many photos at once. */
    async applyTags(ids, add, remove) {
        return this.request('POST', '/api/tags/apply', { ids, add, remove });
    }

    /** Give a photo a heart (true) or take it away (false). */
    async setFavorite(id, favorite) {
        return this.request('PUT', `/api/media/${id}/favorite`, { favorite });
    }

    /**
     * Send a request, with body as JSON if there is one.
     * @returns {Promise<any>} the JSON answer, or null for "204 No Content"
     */
    async request(method, url, body) {
        const options = { method };
        if (body !== undefined) {
            options.headers = { 'Content-Type': 'application/json' };
            options.body = JSON.stringify(body);
        }
        const response = await fetch(url, options);
        if (!response.ok) {
            throw new Error(`HTTP error! status: ${response.status}`);
        }
        return response.status === 204 ? null : response.json();
    }
}