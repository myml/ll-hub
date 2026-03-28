// Token 管理 JavaScript

let tokensData = [];

// 加载 Token 列表
async function loadTokens() {
    try {
        const response = await fetch('/api/tokens');
        const data = await response.json();
        
        if (data.code === 0) {
            tokensData = data.data.items;
            renderTokens();
        } else {
            alert('加载 Token 列表失败: ' + data.message);
        }
    } catch (error) {
        console.error('Failed to load tokens:', error);
        alert('加载 Token 列表失败');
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
                <span class="token-scopes">${token.scopes || '无权限'}</span>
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
async function createToken(name, scopes) {
    try {
        const response = await fetch('/api/tokens', {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json'
            },
            body: JSON.stringify({
                name: name,
                scopes: scopes
            })
        });

        const data = await response.json();
        
        if (data.code === 0) {
            document.getElementById('token-form').style.display = 'none';
            document.getElementById('token-created').style.display = 'block';
            document.getElementById('new-token-value').textContent = data.data.token;
        } else {
            alert('创建 Token 失败: ' + data.message);
            closeModal();
        }
    } catch (error) {
        console.error('Failed to create token:', error);
        alert('创建 Token 失败');
        closeModal();
    }
}

// 删除 Token
async function deleteToken(tokenId) {
    if (!confirm('确定要删除这个 Token 吗？此操作不可恢复。')) {
        return;
    }

    try {
        const response = await fetch(`/api/tokens/${tokenId}`, {
            method: 'DELETE'
        });

        const data = await response.json();
        
        if (data.code === 0) {
            tokensData = tokensData.filter(t => t.id !== tokenId);
            renderTokens();
        } else {
            alert('删除 Token 失败: ' + data.message);
        }
    } catch (error) {
        console.error('Failed to delete token:', error);
        alert('删除 Token 失败');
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
        const scopes = document.getElementById('token-scopes').value;
        
        if (!name) {
            alert('请输入 Token 名称');
            return;
        }
        
        createToken(name, scopes);
    });

    document.getElementById('token-modal').addEventListener('click', (e) => {
        if (e.target.id === 'token-modal') {
            closeModal();
        }
    });
});