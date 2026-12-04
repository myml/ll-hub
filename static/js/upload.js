// 上传页面 JavaScript

const uploadBox = document.getElementById('upload-box');
const fileInput = document.getElementById('file-input');
const uploadStatus = document.getElementById('upload-status');
const uploadResult = document.getElementById('upload-result');

// 检查登录状态
document.addEventListener('DOMContentLoaded', async () => {
    const isLoggedIn = await checkLoginStatus();
    if (!isLoggedIn) {
        // 未登录，显示提示并禁用上传
        document.querySelector('.upload-section').innerHTML = `
            <div class="login-prompt">
                <p>请先登录后再上传应用</p>
                <div data-login-actions data-login-class="btn-primary"></div>
            </div>
        `;
        // 登录按钮由 /api/auth/providers 动态渲染（失败时不显示按钮）
        fillLoginActions();
    }
});

// 点击上传框触发文件选择
uploadBox.addEventListener('click', () => {
    fileInput.click();
});

// 文件选择事件
fileInput.addEventListener('change', (e) => {
    const file = e.target.files[0];
    if (file) {
        handleFileUpload(file);
    }
});

// 拖拽上传
uploadBox.addEventListener('dragover', (e) => {
    e.preventDefault();
    uploadBox.style.background = '#f0f7ff';
});

uploadBox.addEventListener('dragleave', (e) => {
    e.preventDefault();
    uploadBox.style.background = '';
});

uploadBox.addEventListener('drop', (e) => {
    e.preventDefault();
    uploadBox.style.background = '';
    
    const file = e.dataTransfer.files[0];
    if (file) {
        handleFileUpload(file);
    }
});

// 格式化文件大小
function formatFileSize(bytes) {
    if (bytes === 0) return '0 B';
    const k = 1024;
    const sizes = ['B', 'KB', 'MB', 'GB'];
    const i = Math.floor(Math.log(bytes) / Math.log(k));
    return parseFloat((bytes / Math.pow(k, i)).toFixed(2)) + ' ' + sizes[i];
}

// 处理文件上传
async function handleFileUpload(file) {
    // 验证文件类型
    const lowerName = file.name.toLowerCase();
    const supported = ['.tgz', '.uab'];
    if (!supported.some((ext) => lowerName.endsWith(ext))) {
        alert('仅支持 .tgz、.uab 文件');
        return;
    }

    // 验证文件大小（2GB）
    const maxSize = 2 * 1024 * 1024 * 1024;
    if (file.size > maxSize) {
        alert('文件大小超过 2GB 限制');
        return;
    }

    // 显示上传状态
    uploadBox.style.display = 'none';
    uploadStatus.style.display = 'block';
    uploadResult.style.display = 'none';

    // 创建 FormData
    const formData = new FormData();
    formData.append('file', file);

    try {
        const data = await apiRequest('/api/apps/upload', {
            method: 'POST',
            body: formData,
            headers: {}, // 不设置 Content-Type，让浏览器自动设置
            onProgress: (loaded, total) => {
                const percent = (loaded / total) * 100;
                document.getElementById('progress-fill').style.width = percent + '%';
                document.getElementById('upload-info').textContent = 
                    `已上传 ${formatFileSize(loaded)} / ${formatFileSize(total)}`;
            }
        });

        showUploadResult(data.data);
    } catch (error) {
        console.error('Upload error:', error);
        resetUpload();
    }
}

// 显示上传结果
function showUploadResult(data) {
    uploadStatus.style.display = 'none';
    uploadResult.style.display = 'block';

    document.getElementById('result-name').textContent = data.name;
    document.getElementById('result-id').textContent = data.id_str || data.name;
    document.getElementById('result-version').textContent = data.version;
    document.getElementById('result-size').textContent = formatFileSize(data.size);
}

// 重置上传界面
function resetUpload() {
    uploadBox.style.display = 'flex';
    uploadStatus.style.display = 'none';
    uploadResult.style.display = 'none';
    fileInput.value = '';
    document.getElementById('progress-fill').style.width = '0%';
}
