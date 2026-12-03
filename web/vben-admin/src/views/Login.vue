<script setup lang="ts">
/**
 * Login page: POST /api/v1/auth/login, then store the bearer token.
 * Single-admin model: username is informational, password is the gate.
 */
import { reactive, ref } from 'vue';
import { useRouter } from 'vue-router';
import { ElMessage } from 'element-plus';
import { login } from '#/api/auth';

const router = useRouter();
const form = reactive({ username: 'admin', password: '' });
const loading = ref(false);

async function onSubmit() {
  if (!form.password) {
    ElMessage.warning('请输入密码');
    return;
  }
  loading.value = true;
  try {
    await login(form.username, form.password);
    router.push('/phlogo/dashboard');
  } catch (e) {
    ElMessage.error(String(e));
  } finally {
    loading.value = false;
  }
}
</script>

<template>
  <div class="login-wrap">
    <div class="login-card">
      <div class="login-head">
        <div class="logo-mark">◆</div>
        <h1>Phlogo 管理面板</h1>
        <p class="sub">节点池 · 订阅分发 · 测活监控</p>
      </div>
      <el-form @submit.prevent="onSubmit">
        <el-form-item>
          <el-input
            v-model="form.username"
            size="large"
            placeholder="用户名"
            :prefix-icon="'User'"
          />
        </el-form-item>
        <el-form-item>
          <el-input
            v-model="form.password"
            size="large"
            type="password"
            placeholder="密码"
            show-password
            @keyup.enter="onSubmit"
          />
        </el-form-item>
        <el-button
          type="primary"
          size="large"
          class="submit"
          :loading="loading"
          @click="onSubmit"
        >
          登录
        </el-button>
      </el-form>
    </div>
  </div>
</template>

<style scoped>
.login-wrap {
  height: 100vh;
  display: flex;
  align-items: center;
  justify-content: center;
  background: radial-gradient(1200px 600px at 20% -10%, #232a3d 0%, #171a22 55%);
}
.login-card {
  width: 360px;
  padding: 36px 32px;
  background: #20242f;
  border: 1px solid #323947;
  border-radius: 14px;
  box-shadow: 0 18px 60px rgba(0, 0, 0, 0.45);
}
.login-head {
  text-align: center;
  margin-bottom: 26px;
}
.logo-mark {
  font-size: 30px;
  color: #7c9cff;
  margin-bottom: 8px;
}
.login-head h1 {
  margin: 0 0 6px;
  font-size: 20px;
  color: #e8eaf0;
}
.login-head .sub {
  margin: 0;
  color: #8b91a3;
  font-size: 12px;
}
.submit {
  width: 100%;
}
</style>