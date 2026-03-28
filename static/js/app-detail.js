// 应用详情页面逻辑

const appDetailState = {
    user: null,
    appId: null,
    app: null,
    page: 1,
    pageSize: 20,
    isOwner: false
};

// 获取URL参数
function getUrlParam(param) {
    const urlParams = new URLSearchParams(window.location.search);
    return urlParams.get(param);
}

// 加载应用详情
async function loadAppDetail() {
    appDetailState.appId = getUrlParam('id');
    
    if (!appDetailState.appId) {
        document.getElementById('app-detail').innerHTML = '<div class="error">应用ID无效</div>';
        return;
    }

    try {
        const data = await apiRequest(`/api/apps/${appDetailState.appId}`);
        appDetailState.app = data.data;
        appDetailState.isOwner = appDetailState.user && appDetailState.user.id === data.data.owner?.id;
        
        renderAppDetail(data.data);
        loadVersions();
    } catch (error) {
        document.getElementById('app-detail').innerHTML = '<div class="error">加载应用详情失败</div>';
    }
}

// 渲染应用详情
function renderAppDetail(app) {
    document.title = `${app.name} - Linglong Hub`;
    
    const ownerName = app.owner?.nickname || app.owner?.username || 'Unknown';
    const ownerAvatarUrl = app.owner?.avatar_url || '';
    const ownerAvatarHtml = ownerAvatarUrl
        ? `<img src="${ownerAvatarUrl}" alt="${ownerName}" class="avatar-small">`
        : `<span class="avatar-small-placeholder">${ownerName.charAt(0).toUpperCase()}</span>`;
    
    document.getElementById('app-detail').innerHTML = `
        <section class="app-detail-header">
            <div class="app-info">
                <h1>${app.name}</h1>
                <p class="app-id">${app.id_str}</p>
                <p class="app-description">${app.description || '暂无描述'}</p>
                <div class="app-meta">
                    <span class="app-kind">${app.kind}</span>
                    <span class="app-base">Base: ${app.base || 'N/A'}</span>
                    <span class="app-owner">
                        ${ownerAvatarHtml}
                        ${ownerName}
                    </span>
                </div>
            </div>
            ${appDetailState.isOwner ? `
                <div class="app-actions">
                    <a href="/static/upload.html" class="btn-primary">上传新版本</a>
                    <button class="btn-delete" onclick="deleteApp()">删除应用</button>
                </div>
            ` : ''}
        </section>
    `;
}

// 加载版本列表
async function loadVersions() {
    const { page, pageSize, appId } = appDetailState;
    const params = new URLSearchParams({
        page: page,
        page_size: pageSize
    });

    try {
        const data = await apiRequest(`/api/apps/${appId}/versions?${params}`);
        renderVersions(data.data.items);
        renderVersionsPagination(data.data.total);
    } catch (error) {
        document.getElementById('versions-list').innerHTML = '<div class="error">加载版本列表失败</div>';
    }
}

// 渲染版本列表
function renderVersions(versions) {
    const versionsList = document.getElementById('versions-list');
    
    if (versions.length === 0) {
        versionsList.innerHTML = '<div class="empty-state">暂无版本</div>';
        return;
    }

    versionsList.innerHTML = `
        <table class="versions-table">
            <thead>
                <tr>
                    <th>版本</th>
                    <th>通道</th>
                    <th>架构</th>
                    <th>模块</th>
                    <th>大小</th>
                    <th>上传时间</th>
                    ${appDetailState.isOwner ? '<th>操作</th>' : ''}
                </tr>
            </thead>
            <tbody>
                ${versions.map(version => `
                    <tr data-version-id="${version.id}">
                        <td>${version.version}</td>
                        <td><span class="channel-badge">${version.channel}</span></td>
                        <td>${version.arch}</td>
                        <td>${version.module}</td>
                        <td>${formatSize(version.size)}</td>
                        <td>${formatDate(version.created_at)}</td>
                        ${appDetailState.isOwner ? `
                            <td>
                                <button class="btn-delete" onclick="deleteVersion(${version.id})">删除</button>
                            </td>
                        ` : ''}
                    </tr>
                `).join('')}
            </tbody>
        </table>
    `;
}

// 渲染版本分页
function renderVersionsPagination(total) {
    const totalPages = Math.ceil(total / appDetailState.pageSize);
    const pagination = document.getElementById('pagination');

    if (totalPages <= 1) {
        pagination.innerHTML = '';
        return;
    }

    let buttons = [];
    
    if (appDetailState.page > 1) {
        buttons.push(`<button data-page="${appDetailState.page - 1}">上一页</button>`);
    }

    for (let i = 1; i <= totalPages; i++) {
        if (i === appDetailState.page || i === 1 || i === totalPages || 
            (i >= appDetailState.page - 2 && i <= appDetailState.page + 2)) {
            buttons.push(`<button data-page="${i}" class="${i === appDetailState.page ? 'active' : ''}">${i}</button>`);
        } else if (buttons[buttons.length - 1] !== '...') {
            buttons.push('...');
        }
    }

    if (appDetailState.page < totalPages) {
        buttons.push(`<button data-page="${appDetailState.page + 1}">下一页</button>`);
    }

    pagination.innerHTML = buttons.join('');

    pagination.querySelectorAll('button[data-page]').forEach(btn => {
        btn.addEventListener('click', () => {
            appDetailState.page = parseInt(btn.dataset.page);
            loadVersions();
            window.scrollTo({ top: 0, behavior: 'smooth' });
        });
    });
}

// 删除应用
async function deleteApp() {
    if (!confirm('确定要删除这个应用吗？所有版本都会被删除，此操作不可撤销。')) {
        return;
    }

    try {
        await apiRequest(`/api/apps/${appDetailState.appId}`, {
            method: 'DELETE'
        });
        
        alert('应用删除成功');
        window.location.href = '/static/my-apps.html';
    } catch (error) {
        alert('删除失败: ' + error.message);
    }
}

// 删除版本
async function deleteVersion(versionId) {
    if (!confirm('确定要删除这个版本吗？此操作不可撤销。')) {
        return;
    }

    try {
        await apiRequest(`/api/apps/${appDetailState.appId}/versions/${versionId}`, {
            method: 'DELETE'
        });
        
        alert('版本删除成功');
        loadVersions();
    } catch (error) {
        alert('删除失败: ' + error.message);
    }
}

// 格式化文件大小
function formatSize(bytes) {
    if (!bytes) return 'N/A';
    const units = ['B', 'KB', 'MB', 'GB'];
    let unitIndex = 0;
    let size = bytes;
    
    while (size >= 1024 && unitIndex < units.length - 1) {
        size /= 1024;
        unitIndex++;
    }
    
    return `${size.toFixed(2)} ${units[unitIndex]}`;
}

// 格式化日期
function formatDate(dateString) {
    if (!dateString) return 'N/A';
    const date = new Date(dateString);
    return date.toLocaleDateString('zh-CN', {
        year: 'numeric',
        month: '2-digit',
        day: '2-digit',
        hour: '2-digit',
        minute: '2-digit'
    });
}

// 页面加载完成
document.addEventListener('DOMContentLoaded', async () => {
    await checkLoginStatus();
    appDetailState.user = state.user;
    loadAppDetail();
});
