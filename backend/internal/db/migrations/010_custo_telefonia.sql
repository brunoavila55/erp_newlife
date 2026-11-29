-- Custo interno por unidade (centavos), igual para PF e PJ. Só gerente e admin
-- veem; o orçamento compara custo e receita como a planilha comercial.
alter table products
  add column cost_monthly_cents bigint not null default 0 check (cost_monthly_cents >= 0),
  add column cost_once_cents    bigint not null default 0 check (cost_once_cents >= 0);
alter table product_options
  add column cost_monthly_cents bigint not null default 0 check (cost_monthly_cents >= 0),
  add column cost_once_cents    bigint not null default 0 check (cost_once_cents >= 0);

-- Catálogo de Telefonia Fixa conforme a planilha "Orçamento telefonia fixa".
-- Os produtos de exemplo anteriores ficam inativos (não são apagados): os
-- orçamentos já salvos guardam a cópia dos valores e continuam iguais.
do $$
declare
  st bigint;
  inst bigint;
begin
  select id into st from sale_types where name = 'Telefonia Fixa' order by id limit 1;
  if st is null then
    insert into sale_types (name, description, position)
    values ('Telefonia Fixa', 'Números, ramais, 0800 e instalação', 10)
    returning id into st;
  else
    update products set active = false where sale_type_id = st and active;
    update sale_types set description = 'Números, ramais, 0800 e instalação'
    where id = st and description = 'Linha fixa com ramais e pacote de minutos (preços de exemplo)';
  end if;

  insert into products (sale_type_id, name, description, kind, customer_type, position,
                        cost_monthly_cents, price_pf_monthly_cents, price_pj_monthly_cents) values
    (st, 'Número com ligação por minutagem', '', 'quantity', 'ambos', 10, 580, 990, 990),
    (st, 'Tarifa de ligação local', 'Valor por minuto. Em quantidade, informe os minutos estimados.', 'quantity', 'ambos', 20, 1, 25, 25),
    (st, 'Tarifa de ligação longa distância', 'Valor por minuto. Em quantidade, informe os minutos estimados.', 'quantity', 'ambos', 30, 5, 25, 25),
    (st, 'Tarifa de ligação para celular', 'Valor por minuto. Em quantidade, informe os minutos estimados.', 'quantity', 'ambos', 40, 12, 25, 25),
    (st, 'Pacote de 100 minutos', '', 'quantity', 'ambos', 50, 1200, 2500, 2500),
    (st, 'Número com ligação ilimitada (pessoa física)', '', 'quantity', 'pf', 60, 990, 3990, 3990),
    (st, 'Número com ligação ilimitada (pessoa jurídica)', '', 'quantity', 'pj', 70, 1490, 6990, 6990),
    (st, 'Ramal', '', 'quantity', 'ambos', 80, 500, 1990, 1990),
    (st, 'Portabilidade', 'Trazer o número de outra operadora.', 'quantity', 'ambos', 90, 590, 0, 0),
    (st, '0800 com ligação por minutagem', '', 'quantity', 'ambos', 100, 12500, 39000, 39000),
    (st, '0800 com ligação ilimitada', '', 'quantity', 'ambos', 110, 35000, 79000, 79000);

  insert into products (sale_type_id, name, description, kind, required, position)
  values (st, 'Instalação', '', 'single', true, 120)
  returning id into inst;

  insert into product_options (product_id, name, position, cost_once_cents, price_pf_once_cents, price_pj_once_cents) values
    (inst, 'Instalação residencial', 10, 25000, 9000, 9000),
    (inst, 'Instalação corporativa (mediante projeto)', 20, 0, 0, 0);
end $$;
