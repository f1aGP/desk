import { collections } from '../binder/collections.js';
import './material-upload.css';

const dialog = document.querySelector('#material-upload');
const open = document.querySelector('#show-material-upload');
const close = dialog.querySelector('.material-close');
const form = dialog.querySelector('form');
const subject = form.elements.subject;
const fileInput = form.elements.file;
const submit = form.querySelector('[type="submit"]');
const status = dialog.querySelector('.material-status');
const maxPDFBytes = 32 * 1024 * 1024;

for (const { id, title } of collections) subject.add(new Option(title, id));

export function showUpload(id = '') {
  form.reset();
  subject.value = id;
  status.textContent = '';
  dialog.showModal();
  if (id) fileInput.focus();
}
open.addEventListener('click', () => showUpload());
close.addEventListener('click', () => dialog.close());
dialog.addEventListener('cancel', event => { if (submit.disabled) event.preventDefault(); });

form.addEventListener('submit', async event => {
  event.preventDefault();
  if (submit.disabled) return;
  const file = fileInput.files[0];
  if (!file || !subject.value) return;
  if (file.size > maxPDFBytes) {
    status.textContent = '文件超过 32 MiB，请选择较小的 PDF。';
    return;
  }

  const subjectID = subject.value;
  const subjectTitle = subject.selectedOptions[0].text;
  const body = new FormData();
  body.append('file', file);
  const controls = [subject, fileInput, submit, close];
  controls.forEach(control => { control.disabled = true; });
  status.textContent = '正在上传并解析 PDF…';
  try {
    const res = await fetch(`/api/subjects/${encodeURIComponent(subjectID)}/materials`, { method: 'POST', body });
    if (res.status !== 201) {
      const error = await res.json().catch(() => null);
      status.textContent = error?.error || '上传失败，请确认 Gin 后端已启动后重试。';
      return;
    }
    const material = await res.json();
    fileInput.value = '';
    document.dispatchEvent(new CustomEvent('desk:uploaded', { detail: subjectID }));
    const saved = `「${file.name}」已上传至「${subjectTitle}」`;
    status.textContent = material.parse_status === 'ready' ? `${saved}，解析完成。`
      : material.parse_status === 'failed' ? `${saved}，但解析失败。原文件已保留。`
        : `${saved}。`;
  } catch {
    status.textContent = '无法连接上传服务，请确认 Gin 后端已启动后重试。';
  } finally {
    controls.forEach(control => { control.disabled = false; });
  }
});
