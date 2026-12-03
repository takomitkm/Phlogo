<script setup lang="ts">
/**
 * App shell: Qinglong-style dark sidebar + topbar + routed <router-view>.
 * Existing pages (Dashboard/Sources/Nodes/...) are routed children; they render
 * content only, so the chrome lives here once.
 */
import { ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import {
  Odometer,
  Connection,
  Cpu,
  Document,
  DataAnalysis,
  Share,
  User,
  Fold,
  Expand,
} from '@element-plus/icons-vue';
import { logout } from './api/auth';

const route = useRoute();
const router = useRouter();

const collapsed = ref(false);

async function doLogout() {
  try {
    await logout();
  } finally {
    router.push('/login');
  }
}

async function goHome() {
  if (route.path !== '/phlogo/dashboard') router.push('/phlogo/dashboard');
}
</script>

<template>
  <!-- Login (public routes) renders bare full-screen; authenticated routes get the shell. -->
  <router-view v-if="route.meta.public" />
  <el-container v-else class="app-shell">
    <el-aside :width="collapsed ? '64px' : '220px'" class="sidebar">
      <div class="logo">
        <span class="logo-mark">◆</span>
        <span v-show="!collapsed" class="logo-text">Phlogo</span>
      </div>
      <el-menu :default-active="route.path" :collapse="collapsed" router class="side-menu">
        <el-menu-item index="/phlogo/dashboard">
          <el-icon><Odometer /></el-icon>
          <template #title>仪表盘</template>
        </el-menu-item>
        <el-menu-item index="/phlogo/sources">
          <el-icon><Connection /></el-icon>
          <template #title>订阅源</template>
        </el-menu-item>
        <el-menu-item index="/phlogo/nodes">
          <el-icon><Cpu /></el-icon>
          <template #title>节点池</template>
        </el-menu-item>
        <el-menu-item index="/phlogo/checks">
          <el-icon><Document /></el-icon>
          <template #title>测活记录</template>
        </el-menu-item>
        <el-menu-item index="/phlogo/scoring">
          <el-icon><DataAnalysis /></el-icon>
          <template #title>评分配置</template>
        </el-menu-item>
        <el-menu-item index="/phlogo/subscriptions">
          <el-icon><Share /></el-icon>
          <template #title>订阅分发</template>
        </el-menu-item>
        <el-menu-item index="/phlogo/sponsors">
          <el-icon><User /></el-icon>
          <template #title>赞助者</template>
        </el-menu-item>
      </el-menu>
    </el-aside>

    <el-container>
      <el-header class="topbar">
        <div class="topbar-left">
          <el-button text class="collapse-btn" @click="collapsed = !collapsed">
            <el-icon size="18"><Fold v-if="!collapsed" /><Expand v-else /></el-icon>
          </el-button>
          <span class="page-title">{{ (route.meta.title as string) ?? 'Phlogo' }}</span>
        </div>
        <div class="topbar-right">
          <el-button text @click="goHome">首页</el-button>
          <el-button text type="danger" @click="doLogout">退出</el-button>
        </div>
      </el-header>
      <el-main class="main">
        <router-view />
      </el-main>
    </el-container>
  </el-container>
</template>

<style scoped>
.app-shell {
  height: 100vh;
}
.sidebar {
  background: #1b1e28;
  border-right: 1px solid rgba(255, 255, 255, 0.06);
  transition: width 0.2s;
  overflow-x: hidden;
}
.logo {
  display: flex;
  align-items: center;
  gap: 10px;
  height: 56px;
  padding: 0 18px;
  color: #e8eaf0;
  font-weight: 600;
  font-size: 17px;
  white-space: nowrap;
}
.logo-mark {
  color: #7c9cff;
}
.side-menu {
  border-right: none;
  background: transparent;
}
.side-menu :deep(.el-menu-item) {
  color: #a7adbd;
  border-radius: 8px;
  margin: 4px 10px;
  height: 44px;
}
.side-menu :deep(.el-menu-item:hover) {
  background: rgba(255, 255, 255, 0.06);
  color: #e8eaf0;
}
.side-menu :deep(.el-menu-item.is-active) {
  background: #2b3040;
  color: #7c9cff;
}
.topbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  background: #232733;
  border-bottom: 1px solid rgba(255, 255, 255, 0.06);
  color: #d5d9e4;
}
.topbar-left,
.topbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
}
.page-title {
  font-size: 15px;
  font-weight: 600;
}
.main {
  background: #171a22;
  padding: 18px;
  overflow-y: auto;
}
</style>