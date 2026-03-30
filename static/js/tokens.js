// Token 管理 JavaScript

let tokensData = [];

// 加载 Token 列表
async function loadTokens() {
    try {
        const data = await apiRequest('/api/tokens');
        tokensData = data.data.items;
        renderTokens();
    } catch (error) {
        console.error('Failed to load tokens:', error);
    }
}

// 渲染 Token 列表
function renderTokens() {
    const tokensList = document.getElementById('tokens-list');
    
    if (tokensData.length === 0) {
        tokensList.innerHTML = '<div class="empty-state">暂无 Token</div>';
        return;
    }

    tokensList.innerHTML = tokensData.map(token => `
        <div class="token-card" data-id="${token.id}">
            <div class="token-info">
                <h3>${token.name}</h3>
                <p class="token-meta">创建时间: ${formatDate(token.created_at)}</p>
                ${token.last_used_at ? `<p class="token-meta">最后使用: ${formatDate(token.last_used_at)}</p>` : ''}
                <p class="token-meta">拥有全部权限</p>
            </div>
            <button class="btn-delete" onclick="deleteToken(${token.id})">删除</button>
        </div>
    `).join('');
}

// 格式化日期
function formatDate(dateString) {
    const date = new Date(dateString);
    return date.toLocaleString('zh-CN', {
        year: 'numeric',
        month: '2-digit',
        day: '2-digit',
        hour: '2-digit',
        minute: '2-digit'
    });
}

// 创建 Token
async function createToken(name) {
    try {
        const data = await apiRequest('/api/tokens', {
            method: 'POST',
            body: JSON.stringify({
                name: name
            })
        });

        document.getElementById('token-form').style.display = 'none';
        document.getElementById('token-created').style.display = 'block';
        document.getElementById('new-token-value').textContent = data.data.token;
    } catch (error) {
        console.error('Failed to create token:', error);
        closeModal();
    }
}

// 删除 Token
async function deleteToken(tokenId) {
    if (!confirm('确定要删除这个 Token 吗？此操作不可恢复。')) {
        return;
    }

    try {
        await apiRequest(`/api/tokens/${tokenId}`, {
            method: 'DELETE'
        });

        tokensData = tokensData.filter(t => t.id !== tokenId);
        renderTokens();
    } catch (error) {
        console.error('Failed to delete token:', error);
    }
}

// 打开创建 Token 弹窗
function openModal() {
    document.getElementById('token-modal').style.display = 'flex';
    document.getElementById('token-form').style.display = 'block';
    document.getElementById('token-created').style.display = 'none';
    document.getElementById('token-form').reset();
}

// 关闭弹窗
function closeModal() {
    document.getElementById('token-modal').style.display = 'none';
    document.getElementById('token-form').style.display = 'block';
    document.getElementById('token-created').style.display = 'none';
    document.getElementById('token-form').reset();
    loadTokens();
}

// 初始化事件监听
document.addEventListener('DOMContentLoaded', () => {
    // 检查登录状态
    checkLoginStatus();
    
    loadTokens();

    document.getElementById('create-token-btn').addEventListener('click', openModal);

    document.getElementById('token-form').addEventListener('submit', (e) => {
        e.preventDefault();
        const name = document.getElementById('token-name').value;
        
        if (!name) {
            alert('请输入 Token 名称');
            return;
        }
        
        createToken(name);
    });

    document.getElementById('token-modal').addEventListener('click', (e) => {
        if (e.target.id === 'token-modal') {
            closeModal();
        }
    });
});