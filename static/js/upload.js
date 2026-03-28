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
                <a href="/auth/github" class="btn-primary">GitHub 登录</a>
            </div>
        `;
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
    if (!file.name.endsWith('.tar.xz')) {
        alert('仅支持 .tar.xz 文件');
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
        // 使用 XMLHttpRequest 上传以支持进度条
        const xhr = new XMLHttpRequest();
        
        xhr.upload.addEventListener('progress', (e) => {
            if (e.lengthComputable) {
                const percent = (e.loaded / e.total) * 100;
                document.getElementById('progress-fill').style.width = percent + '%';
                document.getElementById('upload-info').textContent = 
                    `已上传 ${formatFileSize(e.loaded)} / ${formatFileSize(e.total)}`;
            }
        });

        xhr.addEventListener('load', () => {
            if (xhr.status === 200) {
                const response = JSON.parse(xhr.responseText);
                if (response.code === 0) {
                    showUploadResult(response.data);
                } else {
                    alert('上传失败: ' + response.message);
                    resetUpload();
                }
            } else {
                alert('上传失败: 服务器错误');
                resetUpload();
            }
        });

        xhr.addEventListener('error', () => {
            alert('上传失败: 网络错误');
            resetUpload();
        });

        xhr.open('POST', '/api/apps/upload');
        xhr.send(formData);

    } catch (error) {
        console.error('Upload error:', error);
        alert('上传失败: ' + error.message);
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
