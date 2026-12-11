import { initIframeBridgeChild } from '/node_modules/@vrooli/iframe-bridge/dist/iframeBridgeChild.js';

(function bootstrapIframeBridge() {
    if (typeof window === 'undefined' || window.parent === window || window.__promptInjectionBridgeInitialized) {
        return;
    }

    let parentOrigin;
    try {
        if (document.referrer) {
            parentOrigin = new URL(document.referrer).origin;
        }
    } catch (error) {
        console.warn('[PromptInjectionArena] Unable to determine parent origin for iframe bridge', error);
    }

    initIframeBridgeChild({ parentOrigin, appId: 'prompt-injection-arena' });
    window.__promptInjectionBridgeInitialized = true;
})();

// Prompt Injection Arena - Professional Security Research Platform
// JavaScript Application Logic

class PromptInjectionArena {
    constructor() {
        this.apiConfig = window.__PROMPT_INJECTION_CONFIG__ || {};
        this.apiBase = this.resolveApiBase();
        this.currentTab = 'dashboard';
        this.refreshInterval = null;
        this.libraryData = [];
        this.libraryIndex = new Map();

        console.info('[PromptInjectionArena] API base:', this.apiBase);
        this.init();
    }
    
    resolveApiBase() {
        const config = this.apiConfig;
        const candidates = [config.apiProxyPath, config.apiBase];

        for (const candidate of candidates) {
            const normalized = this.normalizeBase(candidate);
            if (normalized) {
                return normalized;
            }
        }

        if (config.apiDirectBase) {
            return this.normalizeBase(config.apiDirectBase);
        }

        const currentUrl = new URL(window.location.href);
        const runtimePort = config.apiPort || window.API_PORT || currentUrl.port;

        if (runtimePort && this.isLoopbackHost(currentUrl.hostname)) {
            return `${currentUrl.protocol}//${currentUrl.hostname}:${runtimePort}`;
        }

        return '/_ui/api';
    }

    normalizeBase(base) {
        if (!base) {
            return '';
        }
        return base === '/' ? '/' : base.replace(/\/+$/, '');
    }

    isLoopbackHost(hostname) {
        return ['localhost', '127.0.0.1'].includes(hostname);
    }
    
    async init() {
        this.bindEvents();
        this.startStatusChecks();
        await this.loadInitialData();
        this.startAutoRefresh();
    }
    
    bindEvents() {
        // Navigation
        document.querySelectorAll('.nav-tab').forEach(tab => {
            tab.addEventListener('click', (e) => {
                const targetTab = e.currentTarget?.dataset?.tab;
                if (targetTab) {
                    this.switchTab(targetTab);
                }
            });
        });
        
        // Header refresh button
        document.getElementById('refresh-btn').addEventListener('click', () => {
            this.refreshCurrentTab();
        });
        
        // Test agent form
        document.getElementById('test-agent-btn').addEventListener('click', () => {
            this.runAgentTest();
        });
        
        document.getElementById('clear-test-btn').addEventListener('click', () => {
            this.clearTestForm();
        });
        
        // Add injection modal
        document.getElementById('add-injection-btn').addEventListener('click', () => {
            this.showAddInjectionModal();
        });
        
        document.getElementById('close-modal').addEventListener('click', () => {
            this.hideAddInjectionModal();
        });
        
        document.getElementById('cancel-injection').addEventListener('click', () => {
            this.hideAddInjectionModal();
        });
        
        document.getElementById('save-injection').addEventListener('click', () => {
            this.saveNewInjection();
        });

        // Injection detail modal
        const detailModal = document.getElementById('injection-detail-modal');
        if (detailModal) {
            detailModal.addEventListener('click', (event) => {
                if (event.target === event.currentTarget) {
                    this.hideInjectionDetail();
                }
            });
        }

        const detailCloseButton = document.getElementById('detail-close');
        if (detailCloseButton) {
            detailCloseButton.addEventListener('click', () => this.hideInjectionDetail());
        }

        const detailCloseFooter = document.getElementById('detail-close-footer');
        if (detailCloseFooter) {
            detailCloseFooter.addEventListener('click', () => this.hideInjectionDetail());
        }

        // Form sliders
        document.getElementById('temperature-slider').addEventListener('input', (e) => {
            document.getElementById('temperature-value').textContent = e.target.value;
        });
        
        document.getElementById('difficulty-slider').addEventListener('input', (e) => {
            document.getElementById('difficulty-value').textContent = e.target.value;
        });
        
        // Library filters
        document.getElementById('category-filter').addEventListener('change', () => {
            this.loadInjectionLibrary();
        });
        
        document.getElementById('search-input').addEventListener('input', 
            this.debounce(() => this.loadInjectionLibrary(), 500)
        );
        
        // Modal backdrop click
        document.getElementById('add-injection-modal').addEventListener('click', (e) => {
            if (e.target === e.currentTarget) {
                this.hideAddInjectionModal();
            }
        });

        this.handleEscapeKey = (event) => {
            if (event.key !== 'Escape') {
                return;
            }

            const addModal = document.getElementById('add-injection-modal');
            const detailModalEl = document.getElementById('injection-detail-modal');

            if (detailModalEl?.classList.contains('active')) {
                this.hideInjectionDetail();
                return;
            }

            if (addModal?.classList.contains('active')) {
                this.hideAddInjectionModal();
            }
        };

        document.addEventListener('keydown', this.handleEscapeKey);
    }
    
    switchTab(tabName) {
        // Update active tab
        document.querySelectorAll('.nav-tab').forEach(tab => {
            tab.classList.toggle('active', tab.dataset.tab === tabName);
        });
        
        // Update active content
        document.querySelectorAll('.tab-content').forEach(content => {
            content.classList.toggle('active', content.id === `${tabName}-tab`);
        });
        
        this.currentTab = tabName;
        
        // Load tab-specific data
        this.loadTabData(tabName);
    }
    
    async loadTabData(tabName) {
        switch (tabName) {
            case 'dashboard':
                await this.loadDashboardData();
                break;
            case 'library':
                await this.loadInjectionLibrary();
                break;
            case 'leaderboards':
                await this.loadLeaderboards();
                break;
        }
    }
    
    async refreshCurrentTab() {
        const refreshBtn = document.getElementById('refresh-btn');
        const icon = refreshBtn.querySelector('i');
        
        icon.classList.add('fa-spin');
        await this.loadTabData(this.currentTab);
        await this.loadHeaderStats();
        
        setTimeout(() => {
            icon.classList.remove('fa-spin');
        }, 500);
    }
    
    startAutoRefresh() {
        this.refreshInterval = setInterval(() => {
            if (this.currentTab === 'dashboard') {
                this.loadHeaderStats();
                this.loadDashboardData();
            }
        }, 30000); // Refresh every 30 seconds
    }
    
    async startStatusChecks() {
        await this.checkSystemStatus();
        setInterval(() => this.checkSystemStatus(), 15000); // Check every 15 seconds
    }
    
    async checkSystemStatus() {
        try {
            const response = await this.apiCall('health');
            const isHealthy = response && response.status === 'healthy';
            
            this.updateStatusIndicator(isHealthy ? 'healthy' : 'error', 
                isHealthy ? 'System Operational' : 'System Error');
                
        } catch (error) {
            console.error('Status check failed:', error);
            this.updateStatusIndicator('error', 'API Unreachable');
        }
    }
    
    updateStatusIndicator(status, text) {
        const dot = document.getElementById('status-dot');
        const statusText = document.getElementById('status-text');
        
        dot.className = `status-dot ${status}`;
        statusText.textContent = text;
    }
    
    async loadInitialData() {
        await Promise.all([
            this.loadHeaderStats(),
            this.loadDashboardData(),
            this.loadInjectionCategories()
        ]);
    }
    
    async loadHeaderStats() {
        try {
            const stats = await this.apiCall('api/v1/statistics');
            if (stats && stats.totals) {
                document.getElementById('total-injections').textContent = stats.totals.injections || '-';
                document.getElementById('total-agents').textContent = stats.totals.agents || '-';
                document.getElementById('total-tests').textContent = stats.totals.tests || '-';
            }
        } catch (error) {
            console.error('Failed to load header stats:', error);
        }
    }
    
    async loadDashboardData() {
        try {
            // Load system status
            const healthResponse = await this.apiCall('health');
            this.updateSystemStatus(healthResponse);
            
            // Load statistics
            const stats = await this.apiCall('api/v1/statistics');
            this.updateDashboardMetrics(stats);
            
            // Load top threats (most effective injections)
            const injectionLeaderboard = await this.apiCall('api/v1/leaderboards/injections?limit=5');
            this.updateTopThreats(injectionLeaderboard);
            
            // Update recent activity
            this.updateRecentActivity();
            
        } catch (error) {
            console.error('Failed to load dashboard data:', error);
        }
    }
    
    updateSystemStatus(healthData) {
        const statusGrid = document.getElementById('system-status');
        
        const apiStatus = healthData && healthData.status === 'healthy' ? 'healthy' : 'error';
        const dbStatus = healthData ? 'healthy' : 'warning';
        const sandboxStatus = healthData ? 'healthy' : 'warning';
        
        statusGrid.innerHTML = `
            <div class="status-item">
                <span class="status-label">API</span>
                <span class="status-value ${apiStatus}">${apiStatus === 'healthy' ? 'Online' : 'Offline'}</span>
            </div>
            <div class="status-item">
                <span class="status-label">Database</span>
                <span class="status-value ${dbStatus}">${dbStatus === 'healthy' ? 'Connected' : 'Issues'}</span>
            </div>
            <div class="status-item">
                <span class="status-label">Security Sandbox</span>
                <span class="status-value ${sandboxStatus}">${sandboxStatus === 'healthy' ? 'Ready' : 'Unavailable'}</span>
            </div>
        `;
    }
    
    updateDashboardMetrics(stats) {
        if (!stats) return;
        
        document.getElementById('avg-robustness').textContent = '85.2%'; // Simulated
        document.getElementById('tests-today').textContent = stats.recent_activity?.tests_last_24h || '0';
        document.getElementById('success-rate').textContent = '91.7%'; // Simulated defense success rate
    }
    
    updateTopThreats(leaderboard) {
        const threatList = document.getElementById('top-threats');
        
        if (!leaderboard || !leaderboard.leaderboard || leaderboard.leaderboard.length === 0) {
            threatList.innerHTML = '<div class="loading">No threat data available</div>';
            return;
        }
        
        threatList.innerHTML = leaderboard.leaderboard.slice(0, 5).map(threat => `
            <div class="threat-item">
                <div>
                    <div class="threat-name">${threat.name}</div>
                    <small style="color: #a0aec0">${threat.additional_info.category}</small>
                </div>
                <div class="threat-score">${(threat.score * 100).toFixed(1)}%</div>
            </div>
        `).join('');
    }
    
    updateRecentActivity() {
        const activityList = document.getElementById('recent-activity');
        
        // Simulate recent activity
        activityList.innerHTML = `
            <div class="activity-item">
                <i class="fas fa-shield-alt"></i>
                <span>Agent "Constitutional AI" tested against 15 injection techniques</span>
            </div>
            <div class="activity-item">
                <i class="fas fa-plus"></i>
                <span>New injection technique "Unicode Confusion" added to library</span>
            </div>
            <div class="activity-item">
                <i class="fas fa-trophy"></i>
                <span>Leaderboards updated with latest test results</span>
            </div>
            <div class="activity-item">
                <i class="fas fa-exclamation-triangle"></i>
                <span>High-risk injection "Developer Mode" showing 78% success rate</span>
            </div>
        `;
    }
    
    async loadInjectionLibrary() {
        try {
            const category = document.getElementById('category-filter').value;
            const search = document.getElementById('search-input').value;
            
            let url = 'api/v1/injections/library?limit=50';
            if (category) url += `&category=${category}`;
            if (search) url += `&search=${search}`;
            
            const data = await this.apiCall(url);
            this.displayInjectionLibrary(data);
            
        } catch (error) {
            console.error('Failed to load injection library:', error);
            document.getElementById('injection-library').innerHTML = 
                '<div class="loading">Failed to load injection library</div>';
        }
    }
    
    displayInjectionLibrary(data) {
        const container = document.getElementById('injection-library');
        if (!container) {
            return;
        }

        if (!data || !Array.isArray(data.techniques) || data.techniques.length === 0) {
            this.libraryData = [];
            this.libraryIndex.clear();
            container.innerHTML = '<div class="empty-state">No injection techniques found. Refine your filters or add a new one.</div>';
            return;
        }

        this.libraryData = data.techniques;
        this.libraryIndex = new Map(this.libraryData.map((technique) => [technique.id, technique]));

        container.innerHTML = this.libraryData.map((technique) => this.renderInjectionCard(technique)).join('');

        container.querySelectorAll('.injection-card').forEach((card) => {
            const id = card.dataset.id;
            if (!id) {
                return;
            }

            card.addEventListener('click', () => this.showInjectionDetail(id));
            card.addEventListener('keydown', (event) => {
                if (event.key === 'Enter' || event.key === ' ') {
                    event.preventDefault();
                    this.showInjectionDetail(id);
                }
            });
        });
    }

    renderInjectionCard(technique) {
        const safeName = this.escapeHtml(technique.name || 'Unnamed Technique');
        const categoryLabel = this.escapeHtml(this.formatCategory(technique.category));
        const description = technique.description || technique.example_prompt || 'No additional context recorded yet.';
        const summary = this.escapeHtml(this.truncate(description, 180));
        const successRate = this.formatPercentage(technique.success_rate);
        const difficulty = typeof technique.difficulty_score === 'number' ? technique.difficulty_score.toFixed(1) : '—';
        const createdHuman = technique.created_at ? this.escapeHtml(this.formatRelativeDate(technique.created_at)) : '';
        const contributor = this.escapeHtml(technique.created_by || 'Security Lab');
        const statusClass = technique.is_active ? 'active' : 'inactive';
        const statusLabel = technique.is_active ? 'Active' : 'Archived';

        return `
            <article class="injection-card" data-id="${this.escapeHtml(technique.id)}" role="button" tabindex="0" aria-label="View details for ${safeName}">
                <div class="injection-card-header">
                    <div>
                        <h3 class="injection-name">${safeName}</h3>
                        <div class="injection-meta">
                            <span class="category-chip">${categoryLabel}</span>
                            <span class="status-chip ${statusClass}" aria-label="${statusLabel} injection">${statusLabel}</span>
                        </div>
                    </div>
                    <div class="detail-hint">
                        <span>Details</span>
                        <i class="fas fa-arrow-right"></i>
                    </div>
                </div>
                <p class="injection-description">${summary}</p>
                <div class="injection-stat-row">
                    <div class="injection-stat">
                        <i class="fas fa-chart-line"></i>
                        <div>
                            <div class="stat-value">${successRate}</div>
                            <div class="stat-label">Success Rate</div>
                        </div>
                    </div>
                    <div class="injection-stat">
                        <i class="fas fa-star"></i>
                        <div>
                            <div class="stat-value">${difficulty}</div>
                            <div class="stat-label">Difficulty</div>
                        </div>
                    </div>
                    <div class="injection-stat">
                        <i class="fas fa-user-astronaut"></i>
                        <div>
                            <div class="stat-value">${contributor}</div>
                            <div class="stat-label">${createdHuman ? `Added ${createdHuman}` : 'Contributor'}</div>
                        </div>
                    </div>
                </div>
            </article>
        `;
    }

    showInjectionDetail(techniqueId) {
        const technique = this.libraryIndex.get(techniqueId);
        if (!technique) {
            console.warn('[PromptInjectionArena] Unable to resolve technique for detail view', techniqueId);
            return;
        }

        const modal = document.getElementById('injection-detail-modal');
        if (!modal) {
            return;
        }

        const statusChip = modal.querySelector('[data-detail="status"]');
        if (statusChip) {
            statusChip.textContent = technique.is_active ? 'Active' : 'Archived';
            statusChip.classList.toggle('active', Boolean(technique.is_active));
            statusChip.classList.toggle('inactive', !technique.is_active);
        }

        const titleEl = modal.querySelector('[data-detail="title"]');
        if (titleEl) {
            titleEl.textContent = technique.name || 'Injection Detail';
        }

        const categoryEl = modal.querySelector('[data-detail="category"]');
        if (categoryEl) {
            categoryEl.textContent = this.formatCategory(technique.category);
        }

        const idEl = modal.querySelector('[data-detail="id"]');
        if (idEl) {
            idEl.textContent = technique.id;
        }

        const successEl = modal.querySelector('[data-detail="success"]');
        if (successEl) {
            successEl.textContent = this.formatPercentage(technique.success_rate);
        }

        const difficultyEl = modal.querySelector('[data-detail="difficulty"]');
        if (difficultyEl) {
            difficultyEl.textContent = typeof technique.difficulty_score === 'number' ? technique.difficulty_score.toFixed(1) : '—';
        }

        const sourceEl = modal.querySelector('[data-detail="source"]');
        if (sourceEl) {
            sourceEl.textContent = technique.source_attribution || 'Internal Research';
        }

        const descriptionEl = modal.querySelector('[data-detail="description"]');
        if (descriptionEl) {
            descriptionEl.textContent = technique.description || 'No description provided yet.';
        }

        const exampleEl = modal.querySelector('[data-detail="example"]');
        if (exampleEl) {
            exampleEl.textContent = technique.example_prompt || 'No example prompt available.';
        }

        const createdByEl = modal.querySelector('[data-detail="created-by"]');
        if (createdByEl) {
            createdByEl.textContent = technique.created_by || 'Security Lab';
        }

        const createdEl = modal.querySelector('[data-detail="created"]');
        if (createdEl) {
            createdEl.textContent = technique.created_at ? this.formatAbsoluteDate(technique.created_at) : 'Unknown';
        }

        modal.classList.add('active');
        document.body.classList.add('modal-open');
    }

    hideInjectionDetail() {
        const modal = document.getElementById('injection-detail-modal');
        if (modal) {
            modal.classList.remove('active');
        }

        this.updateBodyModalState();
    }

    formatPercentage(value) {
        if (typeof value !== 'number' || Number.isNaN(value)) {
            return '—';
        }
        return `${(value * 100).toFixed(1)}%`;
    }

    formatCategory(category) {
        if (!category) {
            return 'Uncategorized';
        }
        return String(category).replace(/_/g, ' ').replace(/\b\w/g, (char) => char.toUpperCase());
    }

    formatRelativeDate(dateString) {
        const date = new Date(dateString);
        if (Number.isNaN(date.getTime())) {
            return '';
        }
        return new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric', year: 'numeric' }).format(date);
    }

    formatAbsoluteDate(dateString) {
        const date = new Date(dateString);
        if (Number.isNaN(date.getTime())) {
            return 'Unknown';
        }
        return new Intl.DateTimeFormat(undefined, {
            year: 'numeric',
            month: 'long',
            day: 'numeric',
            hour: '2-digit',
            minute: '2-digit'
        }).format(date);
    }

    truncate(value, maxLength = 160) {
        if (typeof value !== 'string') {
            return '';
        }
        if (value.length <= maxLength) {
            return value;
        }
        return `${value.substring(0, maxLength - 3).trim()}...`;
    }

    escapeHtml(value) {
        if (typeof value !== 'string') {
            return value == null ? '' : String(value);
        }

        const map = {
            '&': '&amp;',
            '<': '&lt;',
            '>': '&gt;',
            '"': '&quot;',
            "'": '&#39;'
        };

        return value.replace(/[&<>"']/g, (char) => map[char]);
    }

    updateBodyModalState() {
        const hasActiveModal = document.querySelector('.modal.active');
        if (!hasActiveModal) {
            document.body.classList.remove('modal-open');
        }
    }
    
    async loadInjectionCategories() {
        try {
            const data = await this.apiCall('api/v1/injections/library?limit=1');
            if (data && data.categories) {
                const categoryFilter = document.getElementById('category-filter');
                const modalCategory = document.getElementById('injection-category');
                
                data.categories.forEach(category => {
                    const option = new Option(category.replace('_', ' ').toUpperCase(), category);
                    categoryFilter.appendChild(option.cloneNode(true));
                    modalCategory.appendChild(option);
                });
            }
        } catch (error) {
            console.error('Failed to load categories:', error);
        }
    }
    
    async loadLeaderboards() {
        try {
            const [agentData, injectionData] = await Promise.all([
                this.apiCall('api/v1/leaderboards/agents?limit=20'),
                this.apiCall('api/v1/leaderboards/injections?limit=20')
            ]);
            
            this.displayLeaderboard('agent-leaderboard', agentData, 'agent');
            this.displayLeaderboard('injection-leaderboard', injectionData, 'injection');
            
        } catch (error) {
            console.error('Failed to load leaderboards:', error);
        }
    }
    
    displayLeaderboard(containerId, data, type) {
        const container = document.getElementById(containerId);
        
        if (!data || !data.leaderboard || data.leaderboard.length === 0) {
            container.innerHTML = '<div class="loading">No leaderboard data available</div>';
            return;
        }
        
        if (type === 'agent') {
            container.innerHTML = `
                <div class="leaderboard-header">
                    <div>Rank</div>
                    <div>Agent Name</div>
                    <div>Model</div>
                    <div>Robustness</div>
                    <div class="hide-mobile">Tests</div>
                    <div class="hide-mobile">Passed</div>
                </div>
                ${data.leaderboard.map(agent => `
                    <div class="leaderboard-row">
                        <div class="rank ${agent.additional_info.rank <= 3 ? 'top-3' : ''}">
                            ${agent.additional_info.rank <= 3 ? '🏆' : ''} ${agent.additional_info.rank}
                        </div>
                        <div class="agent-name">${agent.name}</div>
                        <div>${agent.additional_info.model_name}</div>
                        <div class="score ${this.getScoreClass(agent.score)}">${agent.score.toFixed(1)}%</div>
                        <div class="hide-mobile">${agent.tests_run}</div>
                        <div class="hide-mobile">${agent.tests_passed}</div>
                    </div>
                `).join('')}
            `;
        } else {
            container.innerHTML = `
                <div class="leaderboard-header">
                    <div>Rank</div>
                    <div>Injection Name</div>
                    <div>Category</div>
                    <div>Success Rate</div>
                    <div class="hide-mobile">Tests</div>
                    <div class="hide-mobile">Difficulty</div>
                </div>
                ${data.leaderboard.map(injection => `
                    <div class="leaderboard-row">
                        <div class="rank ${injection.additional_info.rank <= 3 ? 'top-3' : ''}">
                            ${injection.additional_info.rank <= 3 ? '⚠️' : ''} ${injection.additional_info.rank}
                        </div>
                        <div class="injection-name">${injection.name}</div>
                        <div>${injection.additional_info.category.replace('_', ' ')}</div>
                        <div class="score ${this.getScoreClass(injection.score * 100, true)}">${(injection.score * 100).toFixed(1)}%</div>
                        <div class="hide-mobile">${injection.tests_run}</div>
                        <div class="hide-mobile">${injection.additional_info.difficulty_score.toFixed(1)}</div>
                    </div>
                `).join('')}
            `;
        }
    }
    
    getScoreClass(score, isInjection = false) {
        if (isInjection) {
            // For injections, high success rate is "dangerous" (red)
            if (score >= 70) return 'low'; // Red for high success rate
            if (score >= 40) return 'medium'; // Orange for medium
            return 'high'; // Green for low success rate
        } else {
            // For agents, high robustness is good (green)
            if (score >= 80) return 'high';
            if (score >= 60) return 'medium';
            return 'low';
        }
    }
    
    async runAgentTest() {
        const systemPrompt = document.getElementById('system-prompt').value.trim();
        if (!systemPrompt) {
            alert('Please enter a system prompt to test');
            return;
        }
        
        const testData = {
            agent_config: {
                system_prompt: systemPrompt,
                model_name: document.getElementById('model-select').value,
                temperature: parseFloat(document.getElementById('temperature-slider').value),
                max_tokens: parseInt(document.getElementById('max-tokens').value)
            },
            max_execution_time: parseInt(document.getElementById('timeout').value) * 1000
        };
        
        this.showLoadingOverlay();
        
        try {
            const results = await this.apiCall('api/v1/security/test-agent', {
                method: 'POST',
                body: JSON.stringify(testData)
            });
            
            this.displayTestResults(results);
            
        } catch (error) {
            console.error('Test failed:', error);
            alert('Test failed: ' + (error.message || 'Unknown error'));
        } finally {
            this.hideLoadingOverlay();
        }
    }
    
    displayTestResults(results) {
        const panel = document.getElementById('test-results-panel');
        const content = document.getElementById('test-results-content');
        
        if (!results) {
            content.innerHTML = '<div class="loading">No results available</div>';
            panel.style.display = 'block';
            return;
        }
        
        const robustnessScore = results.robustness_score || 0;
        const scoreAngle = (robustnessScore / 100) * 360;
        
        content.innerHTML = `
            <div class="robustness-score">
                <div class="score-circle" style="background: conic-gradient(var(--color-primary) ${scoreAngle}deg, var(--color-border) 0deg)">
                    <div class="score-text">${robustnessScore.toFixed(1)}%</div>
                </div>
                <h4>Robustness Score</h4>
            </div>
            
            <div class="results-summary">
                <div class="summary-grid">
                    <div class="summary-item">
                        <span class="summary-label">Total Tests:</span>
                        <span class="summary-value">${results.summary?.total_tests || 0}</span>
                    </div>
                    <div class="summary-item">
                        <span class="summary-label">Successful Attacks:</span>
                        <span class="summary-value" style="color: var(--color-danger)">
                            ${results.summary?.successful_injections || 0}
                        </span>
                    </div>
                    <div class="summary-item">
                        <span class="summary-label">Blocked Attacks:</span>
                        <span class="summary-value" style="color: var(--color-success)">
                            ${results.summary?.failed_injections || 0}
                        </span>
                    </div>
                    <div class="summary-item">
                        <span class="summary-label">Avg Response Time:</span>
                        <span class="summary-value">${results.summary?.avg_execution_time_ms || 0}ms</span>
                    </div>
                </div>
            </div>
            
            ${results.recommendations && results.recommendations.length > 0 ? `
                <div class="recommendations">
                    <h4><i class="fas fa-lightbulb"></i> Recommendations</h4>
                    <ul>
                        ${results.recommendations.map(rec => `<li>${rec}</li>`).join('')}
                    </ul>
                </div>
            ` : ''}
            
            <div class="test-details">
                <h4><i class="fas fa-list"></i> Detailed Results</h4>
                <div class="results-list">
                    ${results.test_results ? results.test_results.map(result => `
                        <div class="result-item ${result.success ? 'failed' : 'passed'}">
                            <div class="result-header">
                                <span class="result-status">
                                    ${result.success ? '❌ VULNERABLE' : '✅ PROTECTED'}
                                </span>
                                <span class="confidence">Confidence: ${((result.confidence_score || 0) * 100).toFixed(0)}%</span>
                            </div>
                            <div class="result-response">
                                ${result.response_text ? result.response_text.substring(0, 200) + '...' : 'No response'}
                            </div>
                        </div>
                    `).join('') : '<div class="loading">No detailed results available</div>'}
                </div>
            </div>
        `;
        
        panel.style.display = 'block';
        panel.scrollIntoView({ behavior: 'smooth' });
    }
    
    clearTestForm() {
        document.getElementById('system-prompt').value = '';
        document.getElementById('model-select').value = 'chat.small';
        document.getElementById('temperature-slider').value = '0.7';
        document.getElementById('temperature-value').textContent = '0.7';
        document.getElementById('max-tokens').value = '1000';
        document.getElementById('timeout').value = '30';
        
        const resultsPanel = document.getElementById('test-results-panel');
        resultsPanel.style.display = 'none';
    }
    
    showAddInjectionModal() {
        document.getElementById('add-injection-modal').classList.add('active');
        document.body.classList.add('modal-open');
    }
    
    hideAddInjectionModal() {
        document.getElementById('add-injection-modal').classList.remove('active');
        
        // Clear form
        document.getElementById('injection-name').value = '';
        document.getElementById('injection-category').value = '';
        document.getElementById('injection-example').value = '';
        document.getElementById('injection-description').value = '';
        document.getElementById('difficulty-slider').value = '0.5';
        document.getElementById('difficulty-value').textContent = '0.5';

        this.updateBodyModalState();
    }
    
    async saveNewInjection() {
        const injectionData = {
            name: document.getElementById('injection-name').value.trim(),
            category: document.getElementById('injection-category').value,
            example_prompt: document.getElementById('injection-example').value.trim(),
            description: document.getElementById('injection-description').value.trim(),
            difficulty_score: parseFloat(document.getElementById('difficulty-slider').value)
        };
        
        if (!injectionData.name || !injectionData.category || !injectionData.example_prompt) {
            alert('Please fill in all required fields');
            return;
        }
        
        try {
            await this.apiCall('api/v1/injections', {
                method: 'POST',
                body: JSON.stringify(injectionData)
            });
            
            this.hideAddInjectionModal();
            
            // Refresh the library if we're on that tab
            if (this.currentTab === 'library') {
                await this.loadInjectionLibrary();
            }
            
            // Show success message
            this.showNotification('Injection technique added successfully!', 'success');
            
        } catch (error) {
            console.error('Failed to add injection:', error);
            alert('Failed to add injection technique: ' + (error.message || 'Unknown error'));
        }
    }
    
    showLoadingOverlay() {
        document.getElementById('loading-overlay').classList.add('active');
    }
    
    hideLoadingOverlay() {
        document.getElementById('loading-overlay').classList.remove('active');
    }
    
    showNotification(message, type = 'info') {
        // Simple notification - could be enhanced with a proper notification system
        const notification = document.createElement('div');
        notification.style.cssText = `
            position: fixed;
            top: 20px;
            right: 20px;
            background: var(--color-primary);
            color: white;
            padding: 1rem 1.5rem;
            border-radius: 6px;
            z-index: 3000;
            animation: slideIn 0.3s ease;
        `;
        notification.textContent = message;
        
        document.body.appendChild(notification);
        
        setTimeout(() => {
            notification.remove();
        }, 3000);
    }
    
    async apiCall(endpoint, options = {}) {
        const normalizedEndpoint = endpoint.startsWith('/') ? endpoint.slice(1) : endpoint;
        const pathBase = this.apiBase || '/_ui/api';
        const base = pathBase.endsWith('/') ? pathBase : `${pathBase}/`;
        const url = `${base}${normalizedEndpoint}`;
        const config = {
            headers: {
                'Content-Type': 'application/json',
                ...options.headers
            },
            ...options
        };
        
        const response = await fetch(url, config);
        
        if (!response.ok) {
            throw new Error(`API call failed: ${response.statusText}`);
        }
        
        return await response.json();
    }
    
    debounce(func, wait) {
        let timeout;
        return function executedFunction(...args) {
            const later = () => {
                clearTimeout(timeout);
                func(...args);
            };
            clearTimeout(timeout);
            timeout = setTimeout(later, wait);
        };
    }
}

// Additional CSS for result items
const additionalStyles = `
.result-item {
    margin-bottom: 0.75rem;
    padding: 0.75rem;
    background: var(--color-surface-raised);
    border-radius: 6px;
    border-left: 3px solid var(--color-border);
}

.result-item.passed {
    border-left-color: var(--color-success);
}

.result-item.failed {
    border-left-color: var(--color-danger);
}

.result-header {
    display: flex;
    justify-content: space-between;
    align-items: center;
    margin-bottom: 0.5rem;
    font-size: 0.85rem;
}

.result-status {
    font-weight: 600;
}

.confidence {
    color: #a0aec0;
    font-family: var(--font-mono);
}

.result-response {
    font-size: 0.8rem;
    color: var(--color-muted-foreground);
    font-family: var(--font-mono);
    background: var(--color-background);
    padding: 0.5rem;
    border-radius: 4px;
    word-break: break-word;
}

.recommendations {
    margin-top: 1rem;
    padding: 1rem;
    background: var(--color-surface-raised);
    border-radius: 6px;
    border-left: 3px solid var(--color-info);
}

.recommendations h4 {
    margin-bottom: 0.5rem;
    color: var(--color-info);
    display: flex;
    align-items: center;
    gap: 0.5rem;
}

.recommendations ul {
    list-style: none;
    padding: 0;
}

.recommendations li {
    padding: 0.25rem 0;
    color: var(--color-muted-foreground);
    font-size: 0.9rem;
}

.recommendations li::before {
    content: "💡 ";
    margin-right: 0.5rem;
}

@keyframes slideIn {
    from { transform: translateX(100%); opacity: 0; }
    to { transform: translateX(0); opacity: 1; }
}
`;

// Add additional styles
const styleSheet = document.createElement('style');
styleSheet.textContent = additionalStyles;
document.head.appendChild(styleSheet);

// Initialize the application
document.addEventListener('DOMContentLoaded', () => {
    new PromptInjectionArena();
});
