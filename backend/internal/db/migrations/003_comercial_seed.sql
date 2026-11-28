-- Dados iniciais. Preços do tipo "Telefonia Fixa" são EXEMPLOS: ajuste no painel do admin.

insert into settings (key, value) values ('comercial', '{
  "company_name": "New Life Fibra",
  "company_doc": "",
  "company_address": "",
  "company_phone": "",
  "company_email": "",
  "quote_validity_days": 7,
  "line_reservation_days": 7,
  "prorata_enabled": true,
  "pdf_enabled": true,
  "pdf_footer": "Proposta sujeita à viabilidade técnica no endereço de instalação.",
  "due_days": [5, 10, 15, 20, 25]
}');

insert into customer_fields (customer_type, field_key, label, field_type, required, position) values
  ('pf', 'nome',        'Nome completo',     'text',     true,  10),
  ('pf', 'cpf',         'CPF',               'cpf',      true,  20),
  ('pf', 'rg',          'RG',                'text',     false, 30),
  ('pf', 'nascimento',  'Data de nascimento','date',     false, 40),
  ('pf', 'telefone',    'Telefone/WhatsApp', 'phone',    true,  50),
  ('pf', 'email',       'E-mail',            'email',    false, 60),
  ('pf', 'cep',         'CEP',               'cep',      false, 70),
  ('pf', 'endereco',    'Endereço de instalação', 'textarea', true, 80),
  ('pj', 'razao_social','Razão social',      'text',     true,  10),
  ('pj', 'nome_fantasia','Nome fantasia',    'text',     false, 20),
  ('pj', 'cnpj',        'CNPJ',              'cnpj',     true,  30),
  ('pj', 'ie',          'Inscrição estadual','text',     false, 40),
  ('pj', 'responsavel', 'Responsável',       'text',     true,  50),
  ('pj', 'cpf_responsavel','CPF do responsável','cpf',   false, 60),
  ('pj', 'telefone',    'Telefone/WhatsApp', 'phone',    true,  70),
  ('pj', 'email',       'E-mail',            'email',    false, 80),
  ('pj', 'cep',         'CEP',               'cep',      false, 90),
  ('pj', 'endereco',    'Endereço de instalação', 'textarea', true, 100);

do $$
declare
  st bigint;
  minutos bigint;
begin
  insert into sale_types (name, description, position)
  values ('Telefonia Fixa', 'Linha fixa com ramais e pacote de minutos (preços de exemplo)', 10)
  returning id into st;

  insert into products (sale_type_id, name, description, kind, required, min_qty, position,
                        price_pf_monthly_cents, price_pj_monthly_cents, price_pf_once_cents, price_pj_once_cents)
  values (st, 'Linha telefônica', 'Número escolhido do estoque de linhas', 'line', true, 1, 10, 4990, 5990, 9900, 9900);

  insert into products (sale_type_id, name, description, kind, included_qty, max_qty, position,
                        price_pf_monthly_cents, price_pj_monthly_cents)
  values (st, 'Ramais', 'O primeiro ramal está incluso', 'quantity', 1, 50, 20, 1500, 1990);

  insert into products (sale_type_id, name, kind, required, position)
  values (st, 'Pacote de minutos', 'single', true, 30)
  returning id into minutos;

  insert into product_options (product_id, name, position, price_pf_monthly_cents, price_pj_monthly_cents) values
    (minutos, '500 minutos',          10, 2990, 3990),
    (minutos, '1.000 minutos',        20, 4990, 5990),
    (minutos, 'Ilimitado fixo local', 30, 7990, 9990);

  insert into products (sale_type_id, name, kind, customer_type, position, price_pj_monthly_cents)
  values (st, 'Gravação de chamadas', 'boolean', 'pj', 40, 2990);
end $$;
