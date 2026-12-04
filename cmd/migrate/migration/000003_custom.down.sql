-- 回滚 000003_custom（demo_note 业务表数据一并删除，属配置态固化的一部分）
DELETE FROM `__PREFIX__crud_log` WHERE table_name='demo_note';
DELETE FROM `__PREFIX__admin_rule` WHERE name='demo' OR name LIKE 'demo/demonote%';
DROP TABLE IF EXISTS `__PREFIX__demo_note`;
