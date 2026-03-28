// 我的应用页面逻辑

const myAppsState = {
    user: null,
    page: 1,
    pageSize: 20
};

// 加载我的应用列表
async function loadMyApps() {
    if (!myAppsState.user) {
        document.getElementById('login-prompt').style.display = 'block';
        document.getElementById('apps-list').style.display = 'none';
        document.getElementById('pagination').style.display = 'none';
        return;
    }

    const { page, pageSize } = myAppsState;
    const params = new URLSearchParams({
        page: page,
        page_size: pageSize,
        user_id: myAppsState.user.id
    });

    try {
        const data = await apiRequest(`/api/apps?${params}`);
        renderMyApps(data.data.items);
        renderMyAppsPagination(data.data.total);
    } catch (error) {
        console.error('Failed to load apps:', error);
    }
}

// 渲染我的应用列表
function renderMyApps(apps) {
    const appsList = document.getElementById('apps-list');
    
    if (apps.length === 0) {
        appsList.innerHTML = '<div class="empty-state">您还没有上传任何应用</div>';
        return;
    }

    appsList.innerHTML = apps.map(app => `
        <div class="app-card">
            <h3 class="app-name">
                <a href="/static/app-detail.html?id=${app.id}">${app.name}</a>
            </h3>
            <p class="app-id">${app.id_str}</p>
            <p class="app-description">${app.description || '暂无描述'}</p>
            <div class="app-meta">
                <span class="app-kind">${app.kind}</span>
                <span class="app-versions">${app.versions_count} 个版本</span>
            </div>
            <div class="app-actions">
                <a href="/static/app-detail.html?id=${app.id}" class="btn-small">查看详情</a>
            </div>
        </div>
    `).join('');
}

// 渲染分页
function renderMyAppsPagination(total) {
    const totalPages = Math.ceil(total / myAppsState.pageSize);
    const pagination = document.getElementById('pagination');

    if (totalPages <= 1) {
        pagination.innerHTML = '';
        return;
    }

    let buttons = [];
    
    if (myAppsState.page > 1) {
        buttons.push(`<button data-page="${myAppsState.page - 1}">上一页</button>`);
    }

    for (let i = 1; i <= totalPages; i++) {
        if (i === myAppsState.page || i === 1 || i === totalPages || 
            (i >= myAppsState.page - 2 && i <= myAppsState.page + 2)) {
            buttons.push(`<button data-page="${i}" class="${i === myAppsState.page ? 'active' : ''}">${i}</button>`);
        } else if (buttons[buttons.length - 1] !== '...') {
            buttons.push('...');
        }
    }

    if (myAppsState.page < totalPages) {
        buttons.push(`<button data-page="${myAppsState.page + 1}">下一页</button>`);
    }

    pagination.innerHTML = buttons.join('');

    pagination.querySelectorAll('button[data-page]').forEach(btn => {
        btn.addEventListener('click', () => {
            myAppsState.page = parseInt(btn.dataset.page);
            loadMyApps();
            window.scrollTo({ top: 0, behavior: 'smooth' });
        });
    });
}

// 页面加载完成
document.addEventListener('DOMContentLoaded', async () => {
    const isLoggedIn = await checkLoginStatus();
    if (state.user) {
        myAppsState.user = state.user;
    }
    loadMyApps();
});
