// Linglong Hub 前端应用

const state = {
    user: null,
    currentRoute: '/',
    page: 1,
    pageSize: 20,
    filter: {
        channel: '',
        kind: '',
        q: ''
    }
};

// 检查登录状态
async function checkLoginStatus() {
    try {
        const response = await fetch('/api/user/info');
        const data = await response.json();

        if (data.code === 0 && data.data) {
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

// 更新导航栏
function updateNavigation() {
    const navUser = document.getElementById('nav-user');

    if (state.user) {
        const avatarUrl = state.user.avatar_url || '';
        const displayName = state.user.nickname || state.user.username;
        const avatarHtml = avatarUrl 
            ? `<img src="${avatarUrl}" alt="${displayName}" class="user-avatar">`
            : `<span class="user-avatar-placeholder">${displayName.charAt(0).toUpperCase()}</span>`;
        
        navUser.innerHTML = `
            <span class="user-info">
                ${avatarHtml}
                <span class="user-name">${displayName}</span>
                <a href="/api/auth/logout" onclick="logout(event)">退出</a>
            </span>
        `;
    } else {
        navUser.innerHTML = `
            <a href="/auth/github" class="btn-login">GitHub 登录</a>
        `;
    }
}

// 登出
async function logout(event) {
    event.preventDefault();

    try {
        await fetch('/api/auth/logout', { method: 'POST' });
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
    try {
        const response = await fetch(url, {
            ...options,
            headers: {
                'Content-Type': 'application/json',
                ...options.headers
            }
        });

        const data = await response.json();

        if (data.code !== 0) {
            throw new Error(data.message);
        }

        return data;
    } catch (error) {
        console.error('API request failed:', error);
        alert('请求失败: ' + error.message);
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

// 渲染应用列表
function renderApps(apps) {
    const appsList = document.getElementById('apps-list');
    
    if (apps.length === 0) {
        appsList.innerHTML = '<div class="empty-state">暂无应用</div>';
        return;
    }

    appsList.innerHTML = apps.map(app => `
        <div class="app-card">
            <h3 class="app-name">${app.name}</h3>
            <p class="app-id">${app.id_str}</p>
            <p class="app-description">${app.description || '暂无描述'}</p>
            <div class="app-meta">
                <span class="app-kind">${app.kind}</span>
                <span class="app-owner">by @${app.owner.username}</span>
            </div>
        </div>
    `).join('');
}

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
    state.page = 1;
    state.filter.q = document.getElementById('search-input').value;
    state.filter.channel = document.getElementById('channel-filter').value;
    state.filter.kind = document.getElementById('kind-filter').value;
    loadApps();
}

// 初始化事件监听
function initEventListeners() {
    // 搜索按钮
    document.getElementById('search-btn').addEventListener('click', handleSearch);

    // 搜索框回车事件
    document.getElementById('search-input').addEventListener('keypress', (e) => {
        if (e.key === 'Enter') {
            handleSearch();
        }
    });
}

// 页面加载完成
document.addEventListener('DOMContentLoaded', () => {
    initEventListeners();
    checkLoginStatus();
    loadApps();
});
