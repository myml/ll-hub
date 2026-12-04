// Linglong Hub 前端应用

const state = {
    user: null,
    currentRoute: '/',
    page: 1,
    pageSize: 20,
    filter: {
        q: '',
        author: '',
        kind: ''
    }
};

// 登录状态请求缓存（多个页面脚本会同时调用，避免重复请求）
let loginStatusPromise = null;

// 检查登录状态（结果缓存，重复调用共用同一个请求）
async function checkLoginStatus() {
    if (!loginStatusPromise) {
        loginStatusPromise = requestLoginStatus();
    }
    return loginStatusPromise;
}

// 实际请求登录状态
async function requestLoginStatus() {
    try {
        const data = await apiRequest('/api/user/info', { silent: true });
        if (data.data) {
            state.user = data.data;
            updateNavigation();
            return true;
        }
    } catch (error) {
        console.error('Failed to check login status:', error);
    }

    state.user = null;
    updateNavigation();
    return false;
}

// 登录提供商缓存（只请求一次；失败后降级为空列表）
let authProvidersPromise = null;

// 获取可用登录提供商（公开接口，失败静默降级，不弹窗）
async function fetchAuthProviders() {
    if (!authProvidersPromise) {
        authProvidersPromise = (async () => {
            try {
                const data = await apiRequest('/api/auth/providers', { silent: true });
                const providers = data.data && data.data.providers;
                return Array.isArray(providers) ? providers : [];
            } catch (error) {
                console.error('Failed to fetch auth providers:', error);
                return [];
            }
        })();
    }
    return authProvidersPromise;
}

// 根据提供商列表生成登录按钮 HTML（providers 为空时返回空字符串）
function loginButtonsHTML(providers, btnClass) {
    if (!providers || providers.length === 0) {
        return '';
    }
    const cls = btnClass || 'btn-primary';
    return providers.map(provider =>
        `<a href="${provider.login_url}" class="${cls}">${provider.display_name} 登录</a>`
    ).join('');
}

// 填充页面中的登录按钮占位容器（[data-login-actions]，class 取 data-login-class）
async function fillLoginActions(root = document) {
    const containers = (root || document).querySelectorAll('[data-login-actions]');
    if (containers.length === 0) {
        return;
    }

    const providers = await fetchAuthProviders();
    containers.forEach(container => {
        const btnClass = container.dataset.loginClass || 'btn-primary';
        container.innerHTML = loginButtonsHTML(providers, btnClass);
    });
}

// 填充使用说明页中的占位符：{{HUB_URL}} 换成当前站点地址，[data-provider-name] 换成登录提供方名称
async function fillGuidePlaceholders(root = document) {
    const scope = root || document;
    const codeBlocks = scope.querySelectorAll('code');
    const providerSlots = scope.querySelectorAll('[data-provider-name]');
    if (codeBlocks.length === 0 && providerSlots.length === 0) {
        return;
    }

    const origin = window.location.origin;
    codeBlocks.forEach(code => {
        if (code.textContent.includes('{{HUB_URL}}')) {
            code.textContent = code.textContent.split('{{HUB_URL}}').join(origin);
        }
    });

    if (providerSlots.length > 0) {
        const providers = await fetchAuthProviders();
        const names = providers.map(provider => provider.display_name || provider.name).join(' / ');
        if (names) {
            providerSlots.forEach(slot => {
                slot.textContent = names;
            });
        }
    }
}

// provider 名 → 展示名（取不到就用原名）
function providerDisplayName(providers, name) {
    const hit = (providers || []).find(provider => provider.name === name);
    return (hit && (hit.display_name || hit.name)) || name || '未知';
}

// 转义属性值，避免昵称/用户名里的引号破坏 data-tooltip
function escapeAttr(value) {
    return String(value == null ? '' : value)
        .replace(/&/g, '&amp;')
        .replace(/"/g, '&quot;')
        .replace(/</g, '&lt;')
        .replace(/>/g, '&gt;');
}

// 更新导航栏
async function updateNavigation() {
    const navUser = document.getElementById('nav-user');
    if (!navUser) {
        return;
    }

    if (state.user) {
        const providers = await fetchAuthProviders();
        // 等待期间状态可能已变化
        if (!state.user) {
            return;
        }

        const avatarUrl = state.user.avatar_url || '';
        const nickname = state.user.nickname || state.user.username;
        const providerName = providerDisplayName(providers, state.user.provider);
        const avatarHtml = avatarUrl
            ? `<img src="${avatarUrl}" alt="${escapeAttr(nickname)}" class="user-avatar">`
            : `<span class="user-avatar-placeholder">${escapeAttr(nickname.charAt(0).toUpperCase())}</span>`;

        // 悬浮框用真实 DOM（而不是 title / ::after 伪元素），文字可选中、可复制
        navUser.innerHTML = `
            <span class="user-info">
                <span class="user-chip" tabindex="0">
                    ${avatarHtml}
                    <span class="user-name">${escapeAttr(nickname)}</span>
                    <span class="user-tooltip" role="tooltip">
                        <span class="user-tooltip-row">
                            <span class="user-tooltip-label">昵称</span>
                            <span class="user-tooltip-value">${escapeAttr(nickname)}</span>
                        </span>
                        <span class="user-tooltip-row">
                            <span class="user-tooltip-label">用户名</span>
                            <span class="user-tooltip-value">${escapeAttr(state.user.username)}</span>
                            <button type="button" class="user-tooltip-copy" data-copy-text="${escapeAttr(state.user.username)}">复制</button>
                        </span>
                        <span class="user-tooltip-row">
                            <span class="user-tooltip-label">登录平台</span>
                            <span class="user-tooltip-value">${escapeAttr(providerName)}</span>
                        </span>
                    </span>
                </span>
                <a href="/api/auth/logout" onclick="logout(event)">退出</a>
            </span>
        `;
    } else {
        // 未登录：清空后按接口返回的提供商渲染登录按钮（失败时不显示按钮）
        navUser.innerHTML = '';
        fetchAuthProviders().then(providers => {
            // 请求期间状态可能已变化，避免覆盖已登录界面
            if (state.user) {
                return;
            }
            navUser.innerHTML = loginButtonsHTML(providers, 'btn-login');
        });
    }
}

// 登出
async function logout(event) {
    event.preventDefault();

    try {
        await apiRequest('/api/auth/logout', { method: 'POST', silent: true });
    } catch (error) {
        console.error('Logout error:', error);
    }

    // 清除 cookie
    document.cookie = 'user_id=; expires=Thu, 01 Jan 1970 00:00:00 UTC; path=/;';

    // 重定向到首页
    window.location.href = '/';
}

// API 请求封装
async function apiRequest(url, options = {}) {
    const { onProgress, silent, ...fetchOptions } = options;
    
    // 如果有进度回调，使用 XMLHttpRequest
    if (onProgress) {
        return new Promise((resolve, reject) => {
            const xhr = new XMLHttpRequest();
            
            xhr.upload.addEventListener('progress', (e) => {
                if (e.lengthComputable) {
                    onProgress(e.loaded, e.total);
                }
            });
            
            xhr.addEventListener('load', () => {
                if (xhr.status >= 200 && xhr.status < 300) {
                    try {
                        const data = JSON.parse(xhr.responseText);
                        if (data.code !== 200) {
                            reject(new Error(data.message));
                        } else {
                            resolve(data);
                        }
                    } catch (error) {
                        reject(error);
                    }
                } else {
                    reject(new Error(`HTTP ${xhr.status}`));
                }
            });
            
            xhr.addEventListener('error', () => {
                reject(new Error('Network error'));
            });
            
            xhr.open(fetchOptions.method || 'GET', url);
            
            // 设置 headers
            if (fetchOptions.headers) {
                Object.entries(fetchOptions.headers).forEach(([key, value]) => {
                    xhr.setRequestHeader(key, value);
                });
            }
            
            xhr.send(fetchOptions.body);
        });
    }
    
    // 普通请求使用 fetch
    try {
        const response = await fetch(url, {
            ...fetchOptions,
            headers: {
                'Content-Type': 'application/json',
                ...fetchOptions.headers
            }
        });

        const data = await response.json();

        if (data.code !== 200) {
            throw new Error(data.message);
        }

        return data;
    } catch (error) {
        console.error('API request failed:', error);
        if (!silent) {
            alert('请求失败: ' + error.message);
        }
        throw error;
    }
}

// 加载应用列表
async function loadApps() {
    const { page, pageSize, filter } = state;
    const params = new URLSearchParams({
        page: page,
        page_size: pageSize,
        ...filter
    });

    const url = `/api/apps?${params}`;
    const data = await apiRequest(url);

    renderApps(data.data.items);
    renderPagination(data.data.total);
}

// 列表里的开发者只显示昵称，没有昵称时退回用户名
function ownerNickname(owner) {
    if (!owner) {
        return '';
    }
    return (owner.nickname || '').trim() || (owner.username || '').trim();
}

// 详情里的开发者显示：昵称(用户名)；没有昵称或与用户名相同时只显示用户名
// 括号与用户名用灰色样式，和昵称区分开
function ownerLabelHTML(owner) {
    if (!owner) {
        return '';
    }
    const nickname = (owner.nickname || '').trim();
    const username = (owner.username || '').trim();
    if (!nickname || nickname === username) {
        return escapeAttr(username);
    }
    return `${escapeAttr(nickname)}<span class="owner-username">(${escapeAttr(username)})</span>`;
}

// 渲染应用列表
function renderApps(apps) {
    const appsList = document.getElementById('apps-list');

    if (apps.length === 0) {
        appsList.innerHTML = '<div class="empty-state">暂无应用</div>';
        return;
    }

    appsList.innerHTML = apps.map(app => `
        <div class="app-card" onclick="showInstallModal(${JSON.stringify(app).replace(/"/g, '&quot;')})" style="cursor: pointer;">
            <h3 class="app-name">${app.name}</h3>
            <p class="app-id">${app.id_str}</p>
            <p class="app-description">${app.description || '暂无描述'}</p>
            <div class="app-meta">
                <span class="app-kind">${app.kind}</span>
                <span class="app-owner">by ${ownerNickname(app.owner)}</span>
            </div>
        </div>
    `).join('');
}

// 格式化文件/包大小
function formatSize(bytes) {
    const value = Number(bytes);
    if (!Number.isFinite(value) || value <= 0) return 'N/A';
    const units = ['B', 'KB', 'MB', 'GB', 'TB'];
    let unitIndex = 0;
    let size = value;

    while (size >= 1024 && unitIndex < units.length - 1) {
        size /= 1024;
        unitIndex++;
    }

    return `${size.toFixed(2)} ${units[unitIndex]}`;
}

// 一个版本会按 module（binary/develop/lang…）拆成多层
function latestModules(app) {
    return Array.isArray(app.latest_modules)
        ? app.latest_modules.filter(m => m && m.module)
        : [];
}

// 详情页等单行场景用分隔符拼成一行
function formatModuleSizes(app, separator = ' · ') {
    const modules = latestModules(app);
    if (modules.length === 0) {
        return formatSize(app.latest_size);
    }
    return modules.map(m => `${m.module} ${formatSize(m.size)}`).join(separator);
}

// 弹窗里用两列网格：模块名左对齐、大小右对齐，数字等宽
function formatModuleSizesHTML(app) {
    const modules = latestModules(app);
    if (modules.length === 0) {
        return escapeAttr(formatSize(app.latest_size));
    }
    const rows = modules.map(m => `
        <span class="module-size-name">${escapeAttr(m.module)}</span>
        <span class="module-size-value">${formatSize(m.size)}</span>
    `).join('');
    return `<span class="module-size-list">${rows}</span>`;
}

// 显示安装对话框
function showInstallModal(app) {
    const modal = document.getElementById('install-modal');
    const appNameEl = document.getElementById('modal-app-name');
    const appIdEl = document.getElementById('modal-app-id');
    const appOwnerEl = document.getElementById('modal-app-owner');
    const appKindEl = document.getElementById('modal-app-kind');
    const appBaseEl = document.getElementById('modal-app-base');
    const appVersionEl = document.getElementById('modal-app-version');
    const appSizeEl = document.getElementById('modal-app-size');
    const appDescEl = document.getElementById('modal-app-description');
    const repoAddCmd = document.getElementById('repo-add-cmd');
    const installCmd = document.getElementById('install-cmd');

    appNameEl.textContent = app.name;
    appIdEl.textContent = app.id_str;
    appOwnerEl.innerHTML = ownerLabelHTML(app.owner);
    appKindEl.textContent = app.kind;

    if (app.base) {
        appBaseEl.textContent = app.base;
    } else {
        appBaseEl.textContent = '-';
    }

    appVersionEl.textContent = app.latest_version || '暂无版本';
    appSizeEl.innerHTML = formatModuleSizesHTML(app);

    appDescEl.textContent = app.description || '暂无描述';
    repoAddCmd.textContent = `ll-cli repo add ${app.owner.username} ${window.location.origin}`;
    installCmd.textContent = `ll-cli install ${app.id_str}`;

    modal.style.display = 'flex';
    setAppUrlParam(app.id_str);
}

// 把当前应用写进地址栏，方便直接复制 URL 分享（?app=com.example.app）
function setAppUrlParam(idStr) {
    const url = new URL(window.location.href);
    if (idStr) {
        url.searchParams.set('app', idStr);
    } else {
        url.searchParams.delete('app');
    }
    history.replaceState(null, '', url);
}

// 打开分享链接里指定的应用（?app=com.example.app）
async function openAppFromUrl() {
    const idStr = new URLSearchParams(window.location.search).get('app');
    if (!idStr) {
        return;
    }
    try {
        const data = await apiRequest(`/api/apps/${encodeURIComponent(idStr)}`);
        if (data && data.data) {
            showInstallModal(data.data);
        }
    } catch (err) {
        console.warn('分享链接里的应用不存在:', idStr, err);
    }
}

// 关闭安装对话框
function closeInstallModal() {
    const modal = document.getElementById('install-modal');
    modal.style.display = 'none';
    setAppUrlParam(null);
}

// 降级复制：Clipboard API 不可用时（http 非安全上下文、旧浏览器）走 execCommand
function fallbackCopyText(text) {
    const textarea = document.createElement('textarea');
    textarea.value = text;
    textarea.setAttribute('readonly', '');
    textarea.style.position = 'fixed';
    textarea.style.top = '-1000px';
    textarea.style.opacity = '0';
    document.body.appendChild(textarea);
    textarea.select();
    let ok = false;
    try {
        ok = document.execCommand('copy');
    } finally {
        document.body.removeChild(textarea);
    }
    if (!ok) {
        throw new Error('execCommand copy failed');
    }
}

// 复制任意文本，btn 用于显示"已复制"反馈
async function copyText(text, btn) {
    try {
        if (navigator.clipboard && window.isSecureContext) {
            await navigator.clipboard.writeText(text);
        } else {
            fallbackCopyText(text);
        }
        if (btn) {
            const originalText = btn.textContent;
            btn.textContent = '已复制';
            setTimeout(() => {
                btn.textContent = originalText;
            }, 1500);
        }
        return true;
    } catch (err) {
        console.error('复制失败:', err);
        alert('复制失败，请手动复制');
        return false;
    }
}

// 复制到剪贴板（event 由调用方传入，不要依赖已废弃的全局 event）
async function copyToClipboard(elementId, event) {
    const element = document.getElementById(elementId);
    if (!element) {
        console.error('复制失败: 找不到元素', elementId);
        return;
    }
    // currentTarget 是绑定事件的按钮本身；调用方没传 event 时只是不改变按钮文案
    await copyText(element.textContent, (event && event.currentTarget) || null);
}

// 悬浮框里的"复制用户名"按钮（事件委托，导航栏内容会重新渲染）
document.addEventListener('click', (event) => {
    const copyBtn = event.target.closest('.user-tooltip-copy');
    if (!copyBtn) {
        return;
    }
    event.preventDefault();
    copyText(copyBtn.dataset.copyText || '', copyBtn);
});

// 点击模态框外部关闭
document.addEventListener('click', (event) => {
    const modal = document.getElementById('install-modal');
    if (event.target === modal) {
        closeInstallModal();
    }
});

// 按 ESC 键关闭模态框
document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape') {
        closeInstallModal();
    }
});

// 渲染分页
function renderPagination(total) {
    const totalPages = Math.ceil(total / state.pageSize);
    const pagination = document.getElementById('pagination');

    if (totalPages <= 1) {
        pagination.innerHTML = '';
        return;
    }

    let buttons = [];
    
    // 上一页
    if (state.page > 1) {
        buttons.push(`<button data-page="${state.page - 1}">上一页</button>`);
    }

    // 页码
    for (let i = 1; i <= totalPages; i++) {
        if (i === state.page || i === 1 || i === totalPages || 
            (i >= state.page - 2 && i <= state.page + 2)) {
            buttons.push(`<button data-page="${i}" class="${i === state.page ? 'active' : ''}">${i}</button>`);
        } else if (buttons[buttons.length - 1] !== '...') {
            buttons.push('...');
        }
    }

    // 下一页
    if (state.page < totalPages) {
        buttons.push(`<button data-page="${state.page + 1}">下一页</button>`);
    }

    pagination.innerHTML = buttons.join('');

    // 绑定点击事件
    pagination.querySelectorAll('button[data-page]').forEach(btn => {
        btn.addEventListener('click', () => {
            state.page = parseInt(btn.dataset.page);
            loadApps();
            window.scrollTo({ top: 0, behavior: 'smooth' });
        });
    });
}

// 搜索功能
function handleSearch() {
    const authorInput = document.getElementById('author-filter');
    state.page = 1;
    state.filter.q = document.getElementById('search-input').value.trim();
    state.filter.author = authorInput ? authorInput.value.trim() : '';
    state.filter.kind = document.getElementById('kind-filter').value;
    loadApps();
}

// 初始化事件监听（仅首页有搜索与列表元素，其他页面直接跳过）
function initEventListeners() {
    const searchBtn = document.getElementById('search-btn');
    const searchInput = document.getElementById('search-input');
    if (!searchBtn || !searchInput) {
        return;
    }

    // 搜索按钮
    searchBtn.addEventListener('click', handleSearch);

    // 搜索框回车事件
    searchInput.addEventListener('keypress', (e) => {
        if (e.key === 'Enter') {
            handleSearch();
        }
    });

    // 作者输入框回车事件
    const authorInput = document.getElementById('author-filter');
    if (authorInput) {
        authorInput.addEventListener('keypress', (e) => {
            if (e.key === 'Enter') {
                handleSearch();
            }
        });
    }
}

// 页面加载完成
document.addEventListener('DOMContentLoaded', () => {
    // 只有首页同时存在搜索框和应用列表，其他页面不执行首页逻辑
    const isHomePage = document.getElementById('search-input') !== null;
    if (isHomePage) {
        initEventListeners();
    }

    // 所有页面都初始化登录状态与导航栏
    checkLoginStatus();

    if (isHomePage) {
        loadApps();
        openAppFromUrl();
    }

    // 填充页面内的登录按钮占位容器（如“请先登录”提示框）
    fillLoginActions();

    // 填充使用说明页的站点地址与登录提供方名称
    fillGuidePlaceholders();
});
