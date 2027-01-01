// Main application entry point
import { API } from './api.js';
import { GalleryRenderer } from './gallery.js';
import { BreadcrumbManager } from './breadcrumb.js';
import { ModalManager } from './modal.js';
import { SidePanelManager } from './sidebar.js';
import { JustifiedLayout } from './justified.js';
import { KeyboardHandler } from './keyboard.js';
import { LoadingManager } from './loading.js';
import { refreshSuggestions } from './tags.js';

class PhotoBrowserApp {
    constructor() {
        this.api = new API();
        this.galleryRenderer = new GalleryRenderer();
        this.breadcrumbManager = new BreadcrumbManager();
        this.modalManager = new ModalManager();
        this.sidePanelManager = new SidePanelManager();
        this.mosaicLayout = new JustifiedLayout();
        this.keyboardHandler = new KeyboardHandler();
        this.loadingManager = new LoadingManager();

        this.currentPath = '/';
        this.currentMedia = [];
        this.currentDirectories = [];

        this.showHidden = false;
        this.onlyFavorites = false;

        this.init();
    }

    async init() {
        try {
            // Initialize all components
            this.setupEventListeners();
            this.keyboardHandler.init(this);

            // Load the folder in the URL (?path=…), and open the photo in ?media=… if any
            const params = new URLSearchParams(window.location.search);
            this.showHidden = params.get('hidden') === '1';
            this.onlyFavorites = params.get('favorites') === '1';
            document.getElementById('show-hidden').checked = this.showHidden;
            document.getElementById('only-favorites').checked = this.onlyFavorites;
            refreshSuggestions(this.api).catch(error => console.error('Loading tags failed:', error));
            await this.loadDirectory(params.get('path') || '/', false);
            const index = this.currentMedia.findIndex(m => m.name === params.get('media'));
            if (index >= 0) {
                this.modalManager.open(this.currentMedia, index);
            }

            console.log('Photo Browser App initialized successfully');
        } catch (error) {
            console.error('Failed to initialize app:', error);
            this.showError('Failed to initialize application');
        }
    }

    setupEventListeners() {
        // Breadcrumb navigation
        this.breadcrumbManager.onNavigate = (path) => {
            this.loadDirectory(path);
        };

        // Gallery item clicks
        this.galleryRenderer.onItemClick = (item, index) => {
            if (item.type === 'folder') {
                this.loadDirectory(item.path);
            } else {
                this.modalManager.open(this.currentMedia, index - this.currentDirectories.length);
            }
        };

        // Gallery item context menu (right-click)
        this.galleryRenderer.onItemRightClick = (item, event) => {
            event.preventDefault();
            if (item.type !== 'folder') {
                this.sidePanelManager.open(item);
            }
        };

        // Hearts and tags, wherever they are clicked or typed
        this.galleryRenderer.onFavoriteClick = (item) => this.toggleFavorite(item);

        // Modal events
        this.modalManager.onNavigate = (direction) => {
            // Navigation handled internally by modal manager
        };

        this.modalManager.onClose = () => {
            // Modal closed
        };

        // Side panel events
        this.sidePanelManager.onDownload = (item) => {
            this.downloadFile(item);
        };

        this.sidePanelManager.onDelete = (item) => {
            this.deleteFile(item);
        };

        this.sidePanelManager.onInfo = (item) => {
            this.showFileInfo(item);
        };

        this.sidePanelManager.onRestore = (item) => {
            this.restoreFile(item);
        };

        // Window resize for mosaic layout
        window.addEventListener('resize', () => {
            this.mosaicLayout.refresh();
        });

        // Browser back/forward navigation
        window.addEventListener('popstate', (event) => {
            const path = event.state?.path || '/';
            this.loadDirectory(path, false);
        });

        // "Show hidden" checkbox: reload the folder with or without hidden items
        document.getElementById('show-hidden').addEventListener('change', (e) => {
            this.showHidden = e.target.checked;
            const url = new URL(window.location);
            if (this.showHidden) {
                url.searchParams.set('hidden', '1');
            } else {
                url.searchParams.delete('hidden');
            }
            history.replaceState(history.state, '', url);
            this.loadDirectory(this.currentPath, false);
        });

        // "Favorites only" checkbox: the same, with ?favorites=1
        document.getElementById('only-favorites').addEventListener('change', (e) => {
            this.onlyFavorites = e.target.checked;
            const url = new URL(window.location);
            if (this.onlyFavorites) {
                url.searchParams.set('favorites', '1');
            } else {
                url.searchParams.delete('favorites');
            }
            history.replaceState(history.state, '', url);
            this.loadDirectory(this.currentPath, false);
        });
    }

    async loadDirectory(path, pushState = true) {
        try {
            this.loadingManager.show();

            // Update current path
            this.currentPath = path;

            // Update browser history
            if (pushState) {
                const url = new URL(window.location);
                url.searchParams.set('path', path);
                url.searchParams.delete('media');
                history.pushState({ path }, '', url);
            }

            // One request: folder, breadcrumbs, previous/next, subfolders and media
            const data = await this.api.getDir(path, 'taken', this.showHidden, this.onlyFavorites);

            this.currentMedia = data.media;
            this.currentDirectories = data.folders;

            this.breadcrumbManager.update(data.breadcrumbs, { previous: data.prev, next: data.next });

            // Combine media and directories for gallery
            const allItems = [...this.currentDirectories, ...this.currentMedia];
            this.galleryRenderer.render(allItems);

            // Apply mosaic layout
            setTimeout(() => {
                this.mosaicLayout.apply();
            }, 100);

        } catch (error) {
            console.error('Failed to load directory:', error);
            this.showError(`Failed to load directory: ${path}`);
        } finally {
            this.loadingManager.hide();
        }
    }

    async downloadFile(item) {
        try {
            this.loadingManager.show(`Downloading ${item.name}...`);

            // A plain link: the browser streams the file to disk, even a 2 GB video.
            const a = document.createElement('a');
            a.href = `/api/file/${item.id}?download=1`;
            document.body.appendChild(a);
            a.click();
            document.body.removeChild(a);

            this.sidePanelManager.showSuccess('File downloaded successfully');

        } catch (error) {
            console.error('Download failed:', error);
            this.sidePanelManager.showError('Download failed');
        } finally {
            this.loadingManager.hide();
        }
    }

    async deleteFile(item) {
        if (!confirm(`Are you sure you want to delete "${item.name}"?`)) {
            return;
        }

        try {
            this.loadingManager.show(`Deleting ${item.name}...`);

            const response = await fetch(`/api/media/${item.id}`, {
                method: 'DELETE'
            });

            if (!response.ok) {
                throw new Error(`HTTP error! status: ${response.status}`);
            }

            this.sidePanelManager.close();
            // Reload: the tile goes away (or turns grey with "Show hidden" on)
            await this.loadDirectory(this.currentPath, false);

        } catch (error) {
            console.error('Delete failed:', error);
            this.sidePanelManager.showError('Delete failed');
        } finally {
            this.loadingManager.hide();
        }
    }

    async restoreFile(item) {
        try {
            const response = await fetch(`/api/media/${item.id}/restore`, {
                method: 'POST'
            });
            if (!response.ok) {
                throw new Error(`HTTP error! status: ${response.status}`);
            }
            this.sidePanelManager.close();
            await this.loadDirectory(this.currentPath, false);
        } catch (error) {
            console.error('Restore failed:', error);
            this.sidePanelManager.showError('Restore failed');
        }
    }

    /**
    * Give a photo a heart, or take it away.
    * @param {Object} item - Media item
    */
    async toggleFavorite(item) {
        try {
            const favorite = !item.favorite;
            await this.api.setFavorite(item.id, favorite);
            item.favorite = favorite; // the same object the tiles, lightbox and side panel show
            this.galleryRenderer.updateFavorite(item);
        } catch (error) {
            console.error('Saving the heart failed:', error);
            alert('Saving the heart failed');
        }
    }

    showFileInfo(item) {
        this.sidePanelManager.showFileInfo(item);
    }

    showError(message) {
        const gallery = document.getElementById('gallery');
        gallery.innerHTML = `
            <div class="error-message">
                <h2>Error</h2>
                <p>${message}</p>
                <button onclick="location.reload()" class="action-btn" style="margin-top: 20px;">
                    Reload Page
                </button>
            </div>
        `;
    }

    // Public API for keyboard shortcuts and external access
    navigateModal(direction) {
        this.modalManager.navigate(direction);
    }

    closeModal() {
        this.modalManager.close();
    }

    toggleSidePanel() {
        this.sidePanelManager.toggle();
    }

    getCurrentMedia() {
        return this.currentMedia;
    }

    getCurrentPath() {
        return this.currentPath;
    }
}

// Initialize app when DOM is loaded
document.addEventListener('DOMContentLoaded', () => {
    // Create and start the app; init() reads ?path= and ?media= itself
    window.photoBrowserApp = new PhotoBrowserApp();
});

export { PhotoBrowserApp };
